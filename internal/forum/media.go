package forum

import (
	"encoding/json"
	"path"
	"strings"
)

const forumUploadPrefix = "forum/"

// forumMediaKeys returns the object keys a post's media field may own. The
// field is client-supplied, so anything that is not a plain path to a file
// under the forum upload folder is ignored. It holds either a single URL or a
// JSON array of URLs.
func forumMediaKeys(field string) []string {
	urls := []string{field}
	var list []string
	if json.Unmarshal([]byte(field), &list) == nil {
		urls = list
	}
	var keys []string
	for _, u := range urls {
		key, ok := strings.CutPrefix(u, "/uploads/")
		if !ok || strings.ContainsAny(key, "%\\?#") || path.Clean(key) != key {
			continue
		}
		if !strings.HasPrefix(key, forumUploadPrefix) || len(key) == len(forumUploadPrefix) {
			continue
		}
		keys = append(keys, key)
	}
	return keys
}

// deletePostFiles removes a deleted post's uploads. Call it only after the
// post row is gone: a file is removed when nothing that remains refers to it,
// and kept whenever that cannot be established.
func (s *Service) deletePostFiles(post ForumPost) {
	for _, field := range []string{post.ImageURL, post.VideoURL} {
		for _, key := range forumMediaKeys(field) {
			referenced, err := s.repo.MediaReferenced(key)
			if err != nil || referenced {
				continue
			}
			_ = s.deleteObject(key)
		}
	}
}

// MediaReferenced reports whether any remaining post or comment mentions key.
// LIKE wildcards inside key can only widen the match, which keeps a file.
func (r *Repository) MediaReferenced(key string) (bool, error) {
	like := "%" + key + "%"
	var n int64
	if err := r.db.Model(&ForumPost{}).Where("image_url LIKE ? OR video_url LIKE ?", like, like).Count(&n).Error; err != nil {
		return false, err
	}
	if n > 0 {
		return true, nil
	}
	if err := r.db.Model(&ForumDraft{}).Where("image_url LIKE ? OR video_url LIKE ?", like, like).Count(&n).Error; err != nil {
		return false, err
	}
	if n > 0 {
		return true, nil
	}
	if err := r.db.Model(&ForumComment{}).Where("image_url LIKE ?", like).Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}
