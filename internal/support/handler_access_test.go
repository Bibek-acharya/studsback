package support

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"testing"
)

// Non-student accounts sign JWTs with IDs from other tables (institution_users,
// provider users), so the same numeric user_id must never reach a student's tickets.
func TestStudentRoutesRejectNonUserAccounts(t *testing.T) {
	for _, role := range []string{"institution", "scholarship_provider", "scholarship_provider_subuser", "unknown_role"} {
		t.Run(role, func(t *testing.T) {
			r, svc, fs, _ := setup(t, true)
			w := postTicket(t, r, "a.png", []byte("png-bytes")) // student 1
			if w.Code != 201 {
				t.Fatalf("student create: %d", w.Code)
			}
			var resp ticketResp
			_ = json.Unmarshal(w.Body.Bytes(), &resp)
			mid := itoa(resp.Data.Messages[0].ID)
			putsBefore := len(fs.puts)

			b, ct := multipartBody(t, okFields, "b.png", []byte("x"))
			checks := []struct {
				name   string
				method string
				path   string
				body   *bytes.Buffer
				ctype  string
			}{
				{"list", "GET", "/api/v1/support/tickets", nil, ""},
				{"get", "GET", "/api/v1/support/tickets/1", nil, ""},
				{"create", "POST", "/api/v1/support/tickets", b, ct},
				{"reply", "POST", "/api/v1/support/tickets/1/messages", bytes.NewBufferString(`{"body":"leak"}`), "application/json"},
				{"download", "GET", "/api/v1/support/tickets/1/messages/" + mid + "/attachment", nil, ""},
			}
			for _, c := range checks {
				var w2 = doAs(r, c.method, c.path, bodyOrNil(c.body), c.ctype, "", role)
				if w2.Code != http.StatusForbidden {
					t.Fatalf("%s: code %d body %s", c.name, w2.Code, w2.Body)
				}
				if strings.Contains(w2.Body.String(), "SS-") {
					t.Fatalf("%s leaked ticket data: %s", c.name, w2.Body)
				}
			}
			if fs.opens != 0 || len(fs.puts) != putsBefore {
				t.Fatalf("store touched: opens %d puts %d", fs.opens, len(fs.puts))
			}
			d, _ := svc.Get(1, 1)
			if len(d.Messages) != 1 {
				t.Fatalf("reply stored: %d messages", len(d.Messages))
			}
			if l, _ := svc.List(1, ""); len(l) != 1 {
				t.Fatalf("ticket created: %d", len(l))
			}
		})
	}
}

func bodyOrNil(b *bytes.Buffer) *bytes.Reader {
	if b == nil {
		return bytes.NewReader(nil)
	}
	return bytes.NewReader(b.Bytes())
}

func TestStudentRoutesAllowStudentAndPlatformAdminUserAccounts(t *testing.T) {
	r, _, _, _ := setup(t, true)
	if w := postTicket(t, r, "", nil); w.Code != 201 {
		t.Fatalf("student create: %d", w.Code)
	}
	for _, role := range []string{"student", "Student", "admin"} {
		if w := doAs(r, "GET", "/api/v1/support/tickets/1", nil, "", "", role); w.Code != 200 {
			t.Fatalf("%s get: %d", role, w.Code)
		}
	}
}

func TestDownloadClosesStoreReader(t *testing.T) {
	r, _, fs, _ := setup(t, true)
	w := postTicket(t, r, "a.png", []byte("png-bytes"))
	var resp ticketResp
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	path := "/api/v1/support/tickets/1/messages/" + itoa(resp.Data.Messages[0].ID) + "/attachment"
	if w := do(r, "GET", path, nil, "", ""); w.Code != 200 || w.Body.String() != "png-bytes" {
		t.Fatalf("download: %d %q", w.Code, w.Body)
	}
	if fs.opens != 1 || fs.closes != 1 {
		t.Fatalf("opens %d closes %d", fs.opens, fs.closes)
	}
}

func TestOversizedBodyReturns413(t *testing.T) {
	r, svc, fs, _ := setup(t, true)
	w := postTicket(t, r, "a.png", make([]byte, 7<<20))
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("code %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Attachment is too large (max 5 MB)") {
		t.Fatalf("body %s", w.Body)
	}
	if len(fs.puts) != 0 {
		t.Fatal("stored")
	}
	if l, _ := svc.List(1, ""); len(l) != 0 {
		t.Fatal("ticket created")
	}
}

type adminDetailResp struct {
	Data struct {
		ID       uint          `json:"id"`
		UserID   uint          `json:"user_id"`
		Messages []MessageView `json:"messages"`
	} `json:"data"`
}

func TestAdminGetTicketShowsFullThreadOfAnyUser(t *testing.T) {
	r, svc, fs, _ := setup(t, true)
	w := postTicket(t, r, "a.png", []byte("png-bytes")) // owned by user 1
	var created ticketResp
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	long := strings.Repeat("detail ", 40) // > 140 runes, beyond last_preview
	if _, err := svc.Reply(context.Background(), 1, 1, long); err != nil {
		t.Fatal(err)
	}

	w = doAs(r, "GET", "/api/v1/admin/support/tickets/1", nil, "", "2", "admin")
	if w.Code != 200 {
		t.Fatalf("admin get: %d %s", w.Code, w.Body)
	}
	var d adminDetailResp
	_ = json.Unmarshal(w.Body.Bytes(), &d)
	if d.Data.UserID != 1 || len(d.Data.Messages) != 2 || d.Data.Messages[1].Body != strings.TrimSpace(long) {
		t.Fatalf("detail: %+v", d.Data)
	}
	if w := doAs(r, "GET", "/api/v1/admin/support/tickets/99", nil, "", "2", "admin"); w.Code != 404 {
		t.Fatalf("missing: %d", w.Code)
	}

	path := "/api/v1/admin/support/tickets/1/messages/" + itoa(created.Data.Messages[0].ID) + "/attachment"
	w = doAs(r, "GET", path, nil, "", "2", "admin")
	if w.Code != 200 || w.Body.String() != "png-bytes" || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("admin download: %d %q", w.Code, w.Body)
	}
	if fs.closes != 1 {
		t.Fatalf("closes %d", fs.closes)
	}

	// The student group still refuses the non-owner.
	if w := do(r, "GET", "/api/v1/support/tickets/1", nil, "", "2"); w.Code != 404 {
		t.Fatalf("student non-owner get: %d", w.Code)
	}
	if w := do(r, "GET", "/api/v1/support/tickets/1/messages/"+itoa(created.Data.Messages[0].ID)+"/attachment", nil, "", "2"); w.Code != 404 {
		t.Fatalf("student non-owner download: %d", w.Code)
	}
}

func TestAdminListIncludesUserID(t *testing.T) {
	r, svc, _, _ := setup(t, true)
	mk(t, svc, 7)
	w := doAs(r, "GET", "/api/v1/admin/support/tickets", nil, "", "2", "admin")
	var resp struct {
		Data []map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if w.Code != 200 || len(resp.Data) != 1 || resp.Data[0]["user_id"] != float64(7) {
		t.Fatalf("admin list: %d %s", w.Code, w.Body)
	}
}

func TestAdminDetailAndDownloadRequireRole(t *testing.T) {
	r, _, fs, _ := setup(t, false)
	w := postTicket(t, r, "a.png", []byte("png-bytes"))
	var created ticketResp
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	for _, p := range []string{
		"/api/v1/admin/support/tickets",
		"/api/v1/admin/support/tickets/1",
		"/api/v1/admin/support/tickets/1/messages/" + itoa(created.Data.Messages[0].ID) + "/attachment",
	} {
		if w := do(r, "GET", p, nil, "", ""); w.Code != 403 {
			t.Fatalf("%s: %d", p, w.Code)
		}
	}
	if fs.opens != 0 {
		t.Fatal("store opened")
	}
}

func keys(m map[string]any) string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// Pins the wire contract the frontend (services/support.api.ts) depends on.
func TestStudentResponseKeySets(t *testing.T) {
	r, _, _, _ := setup(t, true)
	w := postTicket(t, r, "a.png", []byte("png-bytes"))
	if w.Code != 201 {
		t.Fatalf("create: %d", w.Code)
	}
	w = do(r, "POST", "/api/v1/support/tickets/1/messages", strings.NewReader(`{"body":"more"}`), "application/json", "")
	var reply struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &reply)
	if w.Code != 201 || keys(reply.Data) != "id" {
		t.Fatalf("reply keys: %d %s", w.Code, w.Body)
	}

	const summaryKeys = "code,id,last_message_at,last_preview,status,subject,topic"
	w = do(r, "GET", "/api/v1/support/tickets", nil, "", "")
	var list struct {
		Data []map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	if len(list.Data) != 1 || keys(list.Data[0]) != summaryKeys {
		t.Fatalf("list keys: %s", w.Body)
	}

	w = do(r, "GET", "/api/v1/support/tickets/1", nil, "", "")
	var detail struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &detail)
	if keys(detail.Data) != "code,id,last_message_at,last_preview,messages,status,subject,topic" {
		t.Fatalf("detail keys: %s", keys(detail.Data))
	}
	msgs, _ := detail.Data["messages"].([]any)
	if len(msgs) != 2 {
		t.Fatalf("messages: %v", detail.Data["messages"])
	}
	withAtt, _ := msgs[0].(map[string]any)
	without, _ := msgs[1].(map[string]any)
	if keys(withAtt) != "attachment_name,author_type,body,created_at,has_attachment,id" {
		t.Fatalf("attachment message keys: %s", keys(withAtt))
	}
	if keys(without) != "author_type,body,created_at,has_attachment,id" {
		t.Fatalf("plain message keys: %s", keys(without))
	}
}
