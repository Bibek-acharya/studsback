package institution

import (
	"log"
	"net/url"
	"path"
	"strings"

	"gorm.io/gorm"

	"studsphere/backend/internal/shared/storage"
)

// PurgeContent hard-deletes an institution's events, news, blogs and media rows
// and then the uploaded files they (and extraFileURLs, e.g. logo/banner)
// point at. Rows go in one transaction; files are removed afterwards on a best-effort
// basis, since an orphaned object is harmless but a half-deleted institution is not.
// Files are keyed by random name, not by institution, so URLs must be read first.
func PurgeContent(db *gorm.DB, institutionID uint, extraFileURLs ...string) error {
	urls := append([]string{}, extraFileURLs...)

	err := db.Transaction(func(tx *gorm.DB) error {
		var events, news, blogs, media []string
		q := func(model any, col string, dst *[]string) error {
			return tx.Unscoped().Model(model).Where("institution_id = ?", institutionID).Pluck(col, dst).Error
		}
		if err := q(&InstitutionEvent{}, "image_url", &events); err != nil {
			return err
		}
		if err := q(&InstitutionNews{}, "image_url", &news); err != nil {
			return err
		}
		if err := q(&InstitutionBlog{}, "image", &blogs); err != nil {
			return err
		}
		if err := q(&InstitutionMedia{}, "url", &media); err != nil {
			return err
		}
		for _, l := range [][]string{events, news, blogs, media} {
			urls = append(urls, l...)
		}
		for _, m := range []any{&InstitutionEvent{}, &InstitutionNews{}, &InstitutionBlog{}, &InstitutionMedia{}} {
			if err := tx.Unscoped().Where("institution_id = ?", institutionID).Delete(m).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	for _, u := range urls {
		if key := uploadKey(u); key != "" {
			if err := storage.DeleteObject(key); err != nil {
				log.Printf("institution %d purge: delete %q: %v", institutionID, key, err)
			}
		}
	}
	return nil
}

// uploadKey maps a stored upload URL ("/uploads/<key>" or an absolute
// https://*.studsphere.com/uploads/<key>) to its object key, or "" for anything
// else (other hosts, traversal), so a bad row cannot delete other objects.
func uploadKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Host != "" && u.Host != "studsphere.com" && !strings.HasSuffix(u.Host, ".studsphere.com")) {
		return ""
	}
	key, ok := strings.CutPrefix(u.Path, "/uploads/")
	if !ok || key == "" || strings.ContainsAny(key, "\\") || path.Clean(key) != key || strings.HasPrefix(key, "../") || key == ".." {
		return ""
	}
	return key
}
