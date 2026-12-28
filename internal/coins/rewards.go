// The student-facing side of the earn rules: summary, check-in, redemption,
// college ID verification and video watch tracking, plus the staff endpoints.
package coins

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"studsphere/backend/internal/shared/httpx"
	"studsphere/backend/internal/shared/response"
	"studsphere/backend/internal/shared/storage"
	"studsphere/backend/internal/shared/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	verifyPending  = "pending"
	verifyApproved = "approved"
	verifyRejected = "rejected"

	redeemUnpaid    = "unpaid"
	redeemPending   = "pending"
	redeemFulfilled = "fulfilled"

	videoSlotsPerDay = 3
	// A heartbeat further apart than this was a pause, and counts for nothing.
	maxHeartbeatGap  = 30 * time.Second
	minVideoDuration = 60.0
)

// StudentVerification is one student's college ID and its review.
type StudentVerification struct {
	ID         uint      `gorm:"primarykey" json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	UserID     uint      `gorm:"not null;uniqueIndex" json:"user_id"`
	FileName   string    `gorm:"not null" json:"file_name"`
	FileURL    string    `gorm:"not null" json:"-"`
	Status     string    `gorm:"type:varchar(16);not null;index" json:"status"`
	Note       string    `gorm:"not null;default:''" json:"note"`
	ReviewedBy uint      `gorm:"not null;default:0" json:"-"`
}

// RewardRedemption is a paid request that staff deliver.
type RewardRedemption struct {
	ID             uint      `gorm:"primarykey" json:"id"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	UserID         uint      `gorm:"not null;uniqueIndex:idx_redemption_key" json:"user_id"`
	IdempotencyKey string    `gorm:"type:varchar(128);not null;uniqueIndex:idx_redemption_key" json:"-"`
	Reward         string    `gorm:"type:varchar(40);not null" json:"reward"`
	Cost           int64     `gorm:"not null;default:0" json:"cost"`
	Status         string    `gorm:"type:varchar(16);not null;index" json:"status"`
	// Note is the student's delivery details; Delivery is what staff send back.
	Note     string `gorm:"not null;default:''" json:"note"`
	Delivery string `gorm:"not null;default:''" json:"delivery"`
}

// VideoWatch is the watched time the server has seen for one lecture.
type VideoWatch struct {
	ID         uint      `gorm:"primarykey"`
	UserID     uint      `gorm:"not null;uniqueIndex:idx_video_watch"`
	ResourceID uint      `gorm:"not null;uniqueIndex:idx_video_watch"`
	Seconds    float64   `gorm:"not null;default:0"`
	LastAt     time.Time `gorm:"not null"`
	Completed  bool      `gorm:"not null;default:false"`
}

// RewardModels are the tables this file owns, for AutoMigrate.
func RewardModels() []any {
	return []any{&StudentVerification{}, &RewardRedemption{}, &VideoWatch{}}
}

func rewardTitle(code string) string {
	switch code {
	case RewardMockPack:
		return "Premium mock test pack"
	case RewardPaperBundle:
		return "Past-paper bundle"
	case RewardCounselling:
		return "Priority counselling slot"
	case RewardNotebook:
		return "StudSphere notebook"
	}
	return code
}

// RewardsAPI serves the coins page.
type RewardsAPI struct {
	ledger *Ledger
	earner *Earner
	db     *gorm.DB
}

func NewRewardsAPI(ledger *Ledger) *RewardsAPI {
	return &RewardsAPI{ledger: ledger, earner: NewEarner(ledger), db: ledger.repo.db}
}

// RegisterRewardRoutes mounts the student routes behind authMW and the staff
// routes behind the coin admin gate.
func RegisterRewardRoutes(r *gin.Engine, authMW, adminRoleMW gin.HandlerFunc, api *RewardsAPI) {
	student := r.Group("/api/v1/coins", authMW)
	student.GET("/summary", api.Summary)
	student.POST("/check-in", api.CheckIn)
	student.POST("/redeem", api.Redeem)
	student.POST("/verification", api.SubmitVerification)
	student.POST("/videos/:id/heartbeat", api.VideoHeartbeat)

	admin := r.Group("/api/v1/admin/coins", authMW, adminRoleMW)
	admin.GET("/verifications", api.ListVerifications)
	admin.GET("/verifications/:id/file", api.VerificationFile)
	admin.POST("/verifications/:id", api.ReviewVerification)
	admin.GET("/redemptions", api.ListRedemptions)
	admin.POST("/redemptions/:id/fulfil", api.FulfilRedemption)
}

func rewardsUser(c *gin.Context) (uint, bool) {
	id, ok := httpx.CurrentUserID(c)
	if !ok || id == 0 {
		response.Error(c, http.StatusUnauthorized, "Authentication required")
		return 0, false
	}
	return id, true
}

func serverError(c *gin.Context, err error) {
	_ = c.Error(err)
	response.Error(c, http.StatusInternalServerError, "Something went wrong")
}

// ── summary ──────────────────────────────────────────────────────────────────

// EarnTask is one way to earn: its pay and how far this student is through it.
// Limit 0 means no limit.
type EarnTask struct {
	Code     string `json:"code"`
	Coins    int64  `json:"coins"`
	Progress int64  `json:"progress"`
	Limit    int64  `json:"limit"`
}

type rewardOffer struct {
	Code  string `json:"code"`
	Price int64  `json:"price"`
}

// journalsSince counts the student's journals with reason from a moment on.
func (a *RewardsAPI) journalsSince(ctx context.Context, userID uint, reason string, since time.Time) (int64, error) {
	var n int64
	err := a.db.WithContext(ctx).Raw(`SELECT COUNT(DISTINCT j.id) FROM coin_journal j
		JOIN coin_posting p ON p.journal_id = j.id
		JOIN coin_account a ON a.id = p.account_id
		WHERE a.owner_user_id = ? AND a.kind = 'USER' AND j.reason_code = ? AND j.created_at >= ?`,
		userID, reason, since.UTC()).Scan(&n).Error
	return n, err
}

func startOfDay(t time.Time) time.Time {
	t = t.In(nepalTime)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, nepalTime)
}

// startOfWeek is Sunday, the first day of the week in Nepal.
func startOfWeek(t time.Time) time.Time {
	day := startOfDay(t)
	return day.AddDate(0, 0, -int(day.Weekday()))
}

func (a *RewardsAPI) Summary(c *gin.Context) {
	userID, ok := rewardsUser(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	cfg, err := a.ledger.config.Load()
	if err != nil {
		serverError(c, err)
		return
	}
	checkIn, err := a.earner.CheckInStatus(ctx, userID)
	if err != nil {
		serverError(c, err)
		return
	}
	now := a.earner.now()

	var totals struct {
		Earned int64
		Spent  int64
		Week   int64
	}
	err = a.db.WithContext(ctx).Raw(`SELECT
		COALESCE(SUM(CASE WHEN p.amount > 0 THEN p.amount ELSE 0 END), 0) AS earned,
		COALESCE(SUM(CASE WHEN j.entry_type = ? THEN -p.amount ELSE 0 END), 0) AS spent,
		COALESCE(SUM(CASE WHEN j.entry_type = ? AND j.created_at >= ? THEN p.amount ELSE 0 END), 0) AS week
		FROM coin_posting p
		JOIN coin_account a ON a.id = p.account_id
		JOIN coin_journal j ON j.id = p.journal_id
		WHERE a.owner_user_id = ? AND a.kind = 'USER'`,
		EntrySpend, EntryGrant, startOfWeek(now).UTC(), userID).Scan(&totals).Error
	if err != nil {
		serverError(c, err)
		return
	}

	aw := cfg.Awards
	tasks := make([]EarnTask, 0, 13)
	var failed error
	// add reports progress as the journals for reason since a moment, capped at limit.
	add := func(code, reason string, coins, limit int64, since time.Time) {
		if failed != nil || coins <= 0 {
			return
		}
		n, err := a.journalsSince(ctx, userID, reason, since)
		if err != nil {
			failed = err
			return
		}
		if limit > 0 && n > limit {
			n = limit
		}
		tasks = append(tasks, EarnTask{Code: code, Coins: coins, Progress: n, Limit: limit})
	}
	today, week, ever := startOfDay(now), startOfWeek(now), time.Time{}
	add("checkin", ReasonCheckIn, aw.CheckIn, 1, today)
	add("streak", ReasonStreakBonus, aw.StreakBonus, 1, week)
	add("profile", ReasonProfileComplete, aw.ProfileComplete, aw.ProfileInstalments, ever)
	add("verify", ReasonCollegeID, aw.CollegeVerified, 1, ever)
	add("notes", ReasonResourceApproved, aw.ResourceApproved, uploadsPaidPerWeek, week)
	add("paper", ReasonPastPaper, aw.PastPaperApproved, uploadsPaidPerWeek, week)
	add("post", ReasonForumPost, aw.ForumPost, forumPaidPostsPerDay, today)
	add("answer", ReasonAnswerAccepted, aw.AnswerAccepted, 3, today)
	add("review", ReasonCollegeReview, aw.CollegeReview, 0, ever)
	add("invite", ReasonReferralQualified, aw.ReferralReferrer, 0, ever)
	add("mock", ReasonMockFinished, aw.MockFinished, 2, today)
	add("score", ReasonMockHighScore, aw.MockHighScore, 2, today)
	add("video", ReasonVideoWatched, aw.VideoWatched, videoSlotsPerDay, today)
	if failed != nil {
		serverError(c, failed)
		return
	}

	unlocked, err := a.journalsSince(ctx, userID, ReasonResourceUnlock, ever)
	if err != nil {
		serverError(c, err)
		return
	}
	offers := []rewardOffer{}
	for _, code := range []string{RewardMockPack, RewardPaperBundle, RewardCounselling, RewardNotebook} {
		if price, _ := cfg.Rewards.price(code); price > 0 {
			offers = append(offers, rewardOffer{code, price})
		}
	}
	redemptions := []RewardRedemption{}
	if err := a.db.WithContext(ctx).Where("user_id = ? AND status <> ?", userID, redeemUnpaid).
		Order("created_at DESC").Limit(20).Find(&redemptions).Error; err != nil {
		serverError(c, err)
		return
	}
	var verification StudentVerification
	if err := a.db.WithContext(ctx).Where("user_id = ?", userID).Limit(1).Find(&verification).Error; err != nil {
		serverError(c, err)
		return
	}

	response.Success(c, http.StatusOK, "Coin summary", gin.H{
		"earned_total":     totals.Earned,
		"spent_total":      totals.Spent,
		"earned_this_week": totals.Week,
		"unlocked_count":   unlocked,
		"check_in":         checkIn,
		"tasks":            tasks,
		"rewards":          offers,
		"redemptions":      redemptions,
		"verification":     gin.H{"status": verification.Status, "note": verification.Note},
		"prices":           cfg.Prices,
	})
}

func (a *RewardsAPI) CheckIn(c *gin.Context) {
	userID, ok := rewardsUser(c)
	if !ok {
		return
	}
	status, err := a.earner.CheckIn(c.Request.Context(), userID)
	if err != nil {
		serverError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Checked in", status)
}

// ── redeem ───────────────────────────────────────────────────────────────────

func (a *RewardsAPI) Redeem(c *gin.Context) {
	userID, ok := rewardsUser(c)
	if !ok {
		return
	}
	var req struct {
		Reward string `json:"reward"`
		Note   string `json:"note"`
	}
	key := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if err := c.ShouldBindJSON(&req); err != nil || key == "" || len(key) > 100 || len(req.Note) > 500 {
		response.Error(c, http.StatusBadRequest, "A reward and an Idempotency-Key are required")
		return
	}
	cfg, err := a.ledger.config.Load()
	if err != nil {
		serverError(c, err)
		return
	}
	price, known := cfg.Rewards.price(req.Reward)
	if !known || price <= 0 {
		response.Error(c, http.StatusBadRequest, "That reward is not available")
		return
	}
	req.Note = strings.TrimSpace(req.Note)
	if req.Reward == RewardNotebook && req.Note == "" {
		response.Error(c, http.StatusBadRequest, "A delivery address and phone number are required")
		return
	}
	ctx := c.Request.Context()

	row := RewardRedemption{UserID: userID, IdempotencyKey: key, Reward: req.Reward, Cost: price, Status: redeemUnpaid, Note: req.Note}
	if err := a.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		serverError(c, err)
		return
	}
	if err := a.db.WithContext(ctx).Where("user_id = ? AND idempotency_key = ?", userID, key).First(&row).Error; err != nil {
		serverError(c, err)
		return
	}
	if row.Reward != req.Reward {
		response.Error(c, http.StatusConflict, "That request key was used for another reward")
		return
	}
	if row.Status == redeemUnpaid {
		refID := uint64(row.ID)
		_, err := a.ledger.Spend(ctx, SpendRequest{
			UserID: userID, ReasonCode: ReasonRewardRedeem,
			IdempotencyKey: fmt.Sprintf("redeem:%d:%s", userID, key),
			RefType:        row.Reward, RefID: &refID, CreatedBy: fmt.Sprintf("user:%d", userID),
		})
		if errors.Is(err, ErrInsufficientCoins) {
			a.db.WithContext(ctx).Where("id = ? AND status = ?", row.ID, redeemUnpaid).Delete(&RewardRedemption{})
			response.Error(c, http.StatusPaymentRequired, "Not enough coins")
			return
		}
		if err != nil {
			serverError(c, err)
			return
		}
		row.Status = redeemPending
		if err := a.db.WithContext(ctx).Model(&row).Update("status", redeemPending).Error; err != nil {
			serverError(c, err)
			return
		}
	}
	response.Success(c, http.StatusOK, "Redeemed", row)
}

// ── college ID ───────────────────────────────────────────────────────────────

func (a *RewardsAPI) SubmitVerification(c *gin.Context) {
	userID, ok := rewardsUser(c)
	if !ok {
		return
	}
	file, err := c.FormFile("file")
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Choose a photo or PDF of your college ID or admission slip")
		return
	}
	ctx := c.Request.Context()
	var existing StudentVerification
	if err := a.db.WithContext(ctx).Where("user_id = ?", userID).Limit(1).Find(&existing).Error; err != nil {
		serverError(c, err)
		return
	}
	if existing.Status == verifyApproved {
		response.Error(c, http.StatusConflict, "Your college ID is already verified")
		return
	}
	folder := fmt.Sprintf("private/student-ids/%d", userID)
	url, err := utils.SaveUploadedDocument(file, folder)
	if err != nil {
		url, err = utils.SaveUploadedImage(file, folder)
	}
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Failed to upload file: "+err.Error())
		return
	}
	row := StudentVerification{UserID: userID, FileName: file.Filename, FileURL: url, Status: verifyPending}
	if err := a.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"file_name", "file_url", "status", "note", "updated_at"}),
	}).Create(&row).Error; err != nil {
		_ = storage.DeleteObject(objectKey(url))
		serverError(c, err)
		return
	}
	if existing.FileURL != "" && existing.FileURL != url {
		_ = storage.DeleteObject(objectKey(existing.FileURL))
	}
	response.Success(c, http.StatusOK, "Submitted for review", gin.H{"status": verifyPending})
}

// objectKey turns a server-written /uploads URL into its storage key.
func objectKey(url string) string {
	_, key, found := strings.Cut(url, "/uploads/")
	if !found || strings.Contains(key, "..") {
		return ""
	}
	return key
}

type studentRef struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func (a *RewardsAPI) students(ctx context.Context, ids []uint) map[uint]studentRef {
	out := map[uint]studentRef{}
	var rows []struct {
		ID        uint
		FirstName string
		LastName  string
		Email     string
	}
	if len(ids) == 0 || a.db.WithContext(ctx).Table("users").Where("id IN ?", ids).Find(&rows).Error != nil {
		return out
	}
	for _, r := range rows {
		out[r.ID] = studentRef{strings.TrimSpace(r.FirstName + " " + r.LastName), r.Email}
	}
	return out
}

func (a *RewardsAPI) ListVerifications(c *gin.Context) {
	rows := []StudentVerification{}
	if err := a.db.WithContext(c.Request.Context()).Where("status = ?", c.DefaultQuery("status", verifyPending)).
		Order("updated_at").Limit(100).Find(&rows).Error; err != nil {
		serverError(c, err)
		return
	}
	ids := make([]uint, len(rows))
	for i, r := range rows {
		ids[i] = r.UserID
	}
	students := a.students(c.Request.Context(), ids)
	out := make([]gin.H, len(rows))
	for i, r := range rows {
		out[i] = gin.H{"id": r.ID, "file_name": r.FileName, "status": r.Status, "submitted_at": r.UpdatedAt, "student": students[r.UserID]}
	}
	response.Success(c, http.StatusOK, "Verifications", out)
}

func (a *RewardsAPI) VerificationFile(c *gin.Context) {
	var row StudentVerification
	if err := a.db.WithContext(c.Request.Context()).First(&row, "id = ?", c.Param("id")).Error; err != nil {
		response.Error(c, http.StatusNotFound, "Not found")
		return
	}
	r, info, err := storage.Get(objectKey(row.FileURL))
	if err != nil {
		response.Error(c, http.StatusNotFound, "File not found")
		return
	}
	if closer, ok := r.(io.Closer); ok {
		defer closer.Close()
	}
	contentType := "application/octet-stream"
	switch ext := strings.ToLower(row.FileURL[strings.LastIndex(row.FileURL, ".")+1:]); ext {
	case "pdf":
		contentType = "application/pdf"
	case "png", "webp":
		contentType = "image/" + ext
	case "jpg", "jpeg":
		contentType = "image/jpeg"
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "private, no-store")
	c.DataFromReader(http.StatusOK, info.Size, contentType, r, nil)
}

func (a *RewardsAPI) ReviewVerification(c *gin.Context) {
	admin, ok := rewardsUser(c)
	if !ok {
		return
	}
	var req struct {
		Approve bool   `json:"approve"`
		Note    string `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid request")
		return
	}
	ctx := c.Request.Context()
	var row StudentVerification
	if err := a.db.WithContext(ctx).First(&row, "id = ?", c.Param("id")).Error; err != nil {
		response.Error(c, http.StatusNotFound, "Not found")
		return
	}
	status := verifyRejected
	if req.Approve {
		status = verifyApproved
		// Paid first: the key makes a repeat harmless, so a failed update can be retried.
		if _, err := a.ledger.grantSlot(ctx, row.UserID, ReasonCollegeID,
			[]string{fmt.Sprintf("college-id:%d", row.UserID)}, "", 0); err != nil {
			serverError(c, err)
			return
		}
	} else if row.Status == verifyApproved {
		response.Error(c, http.StatusConflict, "Already approved and paid")
		return
	}
	if err := a.db.WithContext(ctx).Model(&row).Updates(map[string]any{"status": status, "note": req.Note, "reviewed_by": admin}).Error; err != nil {
		serverError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Reviewed", gin.H{"status": status})
}

// ── redemptions, staff side ──────────────────────────────────────────────────

func (a *RewardsAPI) ListRedemptions(c *gin.Context) {
	rows := []RewardRedemption{}
	if err := a.db.WithContext(c.Request.Context()).Where("status = ?", c.DefaultQuery("status", redeemPending)).
		Order("created_at").Limit(100).Find(&rows).Error; err != nil {
		serverError(c, err)
		return
	}
	ids := make([]uint, len(rows))
	for i, r := range rows {
		ids[i] = r.UserID
	}
	students := a.students(c.Request.Context(), ids)
	out := make([]gin.H, len(rows))
	for i, r := range rows {
		out[i] = gin.H{"id": r.ID, "reward": r.Reward, "title": rewardTitle(r.Reward), "cost": r.Cost, "note": r.Note,
			"status": r.Status, "delivery": r.Delivery, "created_at": r.CreatedAt, "student": students[r.UserID]}
	}
	response.Success(c, http.StatusOK, "Redemptions", out)
}

func (a *RewardsAPI) FulfilRedemption(c *gin.Context) {
	var req struct {
		Delivery string `json:"delivery"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Delivery) == "" {
		response.Error(c, http.StatusBadRequest, "Say how it was delivered")
		return
	}
	res := a.db.WithContext(c.Request.Context()).Model(&RewardRedemption{}).
		Where("id = ? AND status = ?", c.Param("id"), redeemPending).
		Updates(map[string]any{"status": redeemFulfilled, "delivery": strings.TrimSpace(req.Delivery)})
	if res.Error != nil {
		serverError(c, res.Error)
		return
	}
	if res.RowsAffected == 0 {
		response.Error(c, http.StatusNotFound, "No pending redemption with that id")
		return
	}
	response.Success(c, http.StatusOK, "Marked delivered", gin.H{"status": redeemFulfilled})
}

// ── video watch ──────────────────────────────────────────────────────────────

// VideoHeartbeat adds the time since the last beat and pays once 90% of the
// lecture has been seen.
//
// shortcut: the duration comes from the player, since resources store none. A
// forged one is bounded by wall-clock and the daily cap; store durations at
// upload if that is not enough.
func (a *RewardsAPI) VideoHeartbeat(c *gin.Context) {
	userID, ok := rewardsUser(c)
	if !ok {
		return
	}
	var req struct {
		Duration float64 `json:"duration"`
	}
	resourceID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || c.ShouldBindJSON(&req) != nil || req.Duration < minVideoDuration {
		response.Success(c, http.StatusOK, "Not counted", gin.H{"completed": false, "coins": 0})
		return
	}
	ctx := c.Request.Context()
	var published int64
	if err := a.db.WithContext(ctx).Table("study_resources").
		Where("id = ? AND is_published AND LOWER(resource_type) LIKE ? AND deleted_at IS NULL", resourceID, "%video%").
		Count(&published).Error; err != nil {
		serverError(c, err)
		return
	}
	if published == 0 {
		response.Error(c, http.StatusNotFound, "Lecture not found")
		return
	}

	now := a.earner.now()
	var paid int64
	var done bool
	err = a.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		first := VideoWatch{UserID: userID, ResourceID: uint(resourceID), LastAt: now}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&first).Error; err != nil {
			return err
		}
		var w VideoWatch
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ? AND resource_id = ?", userID, resourceID).First(&w).Error; err != nil {
			return err
		}
		if w.Completed {
			done = true
			return nil
		}
		if gap := now.Sub(w.LastAt); gap > 0 && gap <= maxHeartbeatGap {
			w.Seconds += gap.Seconds()
		}
		w.LastAt = now
		done = w.Seconds >= req.Duration*0.9
		if done {
			coins, err := a.ledger.grantSlot(ctx, userID, ReasonVideoWatched,
				daySlots("video", userID, nepalDay(now), videoSlotsPerDay), RefVideo, resourceID)
			if err != nil {
				return err
			}
			paid, w.Completed = coins, true
		}
		return tx.Save(&w).Error
	})
	if err != nil {
		serverError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Counted", gin.H{"completed": done, "coins": paid})
}
