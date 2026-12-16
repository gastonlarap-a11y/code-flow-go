package terminal

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// An image pasted into a console's composer (AGT-052) reaches the agent as a file: Claude Code
// attaches an image whose path arrives as a paste of its own — measured 2026-12-15 with 2.1.348,
// the path pasted alone became `[Image #1]`, the same path inside a longer paste stayed text. The
// file is kept in the console's folder, so it goes with the console like everything else there.

// attachmentLimit is the largest image a composer may hand over.
const attachmentLimit = 20 << 20

// attachmentKinds are the image types an agent CLI reads, by the extension the file is given.
var attachmentKinds = map[string]bool{"png": true, "jpg": true, "jpeg": true, "gif": true, "webp": true}

var (
	errNoAttachmentFolder = errors.New("this console has no folder to keep an image in")
	errAttachmentKind     = errors.New("only PNG, JPEG, GIF and WebP images can be attached")
	errAttachmentSize     = errors.New("the image is larger than 20 MB")
)

// SaveAttachment writes a base64 image into the folder of the agent console id, and answers its path.
func (r *Registry) SaveAttachment(id, data, ext string) (string, error) {
	if !r.hooks.enabled() || !claudeSessionID.MatchString(id) {
		return "", errNoAttachmentFolder
	}
	if _, live := r.lookup(id); !live {
		return "", errNoSession
	}
	dir := filepath.Join(r.hooks.root, id)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", errNoAttachmentFolder
	}
	if !attachmentKinds[ext] {
		return "", errAttachmentKind
	}
	if base64.StdEncoding.DecodedLen(len(data)) > attachmentLimit+3 {
		return "", errAttachmentSize
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", fmt.Errorf("reading the image: %w", err)
	}
	if len(raw) > attachmentLimit {
		return "", errAttachmentSize
	}
	folder := filepath.Join(dir, "attachments")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", fmt.Errorf("creating the console's image folder: %w", err)
	}
	path := filepath.Join(folder, strconv.FormatInt(time.Now().UnixNano(), 10)+"."+ext)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return "", fmt.Errorf("saving the image: %w", err)
	}
	return path, nil
}
