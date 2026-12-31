package main

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// QSLAttachment describes one file attached to a logging.
type QSLAttachment struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type pendingQSLAttachment struct {
	TempID int64
	Name   string
	Data   []byte
}

func attachmentIsImage(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	if bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) ||
		bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}) ||
		bytes.HasPrefix(data, []byte("GIF87a")) ||
		bytes.HasPrefix(data, []byte("GIF89a")) {
		return true
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return true
	}
	return strings.HasPrefix(http.DetectContentType(data), "image/")
}

func attachmentExtension(data []byte, name string) string {
	if ext := strings.TrimSpace(filepath.Ext(name)); ext != "" {
		return ext
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return ".webp"
	}
	if bytes.HasPrefix(data, []byte("%PDF")) {
		return ".pdf"
	}
	switch http.DetectContentType(data) {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/bmp":
		return ".bmp"
	case "image/webp":
		return ".webp"
	case "application/pdf":
		return ".pdf"
	case "text/plain; charset=utf-8", "text/plain":
		return ".txt"
	}
	return ".bin"
}

// ResetQSLAttachmentDraft discards all pending attachment changes for the
// logging form. It is called whenever the form is opened, cleared, or loads a
// different entry.
func (s *LogService) ResetQSLAttachmentDraft() error {
	s.attachMu.Lock()
	s.attachAdds = nil
	s.attachDeletes = map[int64]bool{}
	s.nextAttachTempID = -1
	s.attachMu.Unlock()
	return nil
}

func (s *LogService) qslAttachmentsFromDB(entryID int64, deletes map[int64]bool) ([]QSLAttachment, error) {
	out := []QSLAttachment{}
	if entryID <= 0 {
		return out, nil
	}
	rows, err := s.db.Query(`SELECT id, name FROM qsl_attachments WHERE logging_id = ? ORDER BY id`, entryID)
	if err != nil {
		return nil, fmt.Errorf("read QSL attachments: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var a QSLAttachment
		if err := rows.Scan(&a.ID, &a.Name); err != nil {
			return nil, fmt.Errorf("read QSL attachment: %w", err)
		}
		if deletes[a.ID] {
			continue
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read QSL attachments: %w", err)
	}
	return out, nil
}

// ListQSLAttachments returns the staged and stored attachments for a logging.
func (s *LogService) ListQSLAttachments(entryID int64) ([]QSLAttachment, error) {
	s.attachMu.Lock()
	deletes := make(map[int64]bool, len(s.attachDeletes))
	for id := range s.attachDeletes {
		deletes[id] = true
	}
	adds := append([]pendingQSLAttachment(nil), s.attachAdds...)
	s.attachMu.Unlock()

	out, err := s.qslAttachmentsFromDB(entryID, deletes)
	if err != nil {
		return nil, err
	}
	for _, a := range adds {
		out = append(out, QSLAttachment{ID: a.TempID, Name: a.Name})
	}
	return out, nil
}

// ChooseQSLAttachFile lets the user pick a file to add to the QSL attachments.
func (s *LogService) ChooseQSLAttachFile(entryID int64) ([]QSLAttachment, error) {
	path, err := chooseFile("Choose QSL Attachment", s.currentSettings().QSLAttachLocation, nil, "addlogging")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(path) == "" {
		return s.ListQSLAttachments(entryID)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read attachment: %w", err)
	}
	if len(data) == 0 {
		return nil, errors.New("the selected attachment file is empty")
	}
	s.attachMu.Lock()
	tempID := s.nextAttachTempID
	s.nextAttachTempID--
	s.attachAdds = append(s.attachAdds, pendingQSLAttachment{
		TempID: tempID,
		Name:   filepath.Base(path),
		Data:   append([]byte(nil), data...),
	})
	s.attachMu.Unlock()
	return s.ListQSLAttachments(entryID)
}

func (s *LogService) lookupAttachmentData(attachmentID int64) (string, []byte, error) {
	if attachmentID < 0 {
		s.attachMu.Lock()
		defer s.attachMu.Unlock()
		for _, a := range s.attachAdds {
			if a.TempID == attachmentID {
				return a.Name, append([]byte(nil), a.Data...), nil
			}
		}
		return "", nil, errors.New("attachment was not found")
	}
	var name string
	var data []byte
	err := s.db.QueryRow(`SELECT name, data FROM qsl_attachments WHERE id = ?`, attachmentID).Scan(&name, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, errors.New("attachment was not found")
	}
	if err != nil {
		return "", nil, fmt.Errorf("read QSL attachment: %w", err)
	}
	return name, data, nil
}

// ViewQSLAttach displays an attachment in the system's default application for
// its file type.
func (s *LogService) ViewQSLAttach(attachmentID int64) error {
	name, data, err := s.lookupAttachmentData(attachmentID)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return errors.New("there is no QSL attachment to view")
	}
	ext := attachmentExtension(data, name)
	file, err := os.CreateTemp("", "swlog-qsl-attach-*"+ext)
	if err != nil {
		return fmt.Errorf("prepare attachment viewer: %w", err)
	}
	path := file.Name()
	if _, err := file.Write(data); err != nil {
		file.Close()
		os.Remove(path)
		return fmt.Errorf("write attachment viewer file: %w", err)
	}
	if err := file.Close(); err != nil {
		os.Remove(path)
		return fmt.Errorf("write attachment viewer file: %w", err)
	}
	if err := openExternalPath(path); err != nil {
		return err
	}
	return nil
}

// DeleteQSLAttach stages deletion of one attachment (or removes a newly added
// pending attachment). The actual database delete happens when the logging
// form is saved.
func (s *LogService) DeleteQSLAttach(entryID, attachmentID int64) ([]QSLAttachment, error) {
	s.attachMu.Lock()
	if attachmentID < 0 {
		filtered := s.attachAdds[:0]
		for _, a := range s.attachAdds {
			if a.TempID != attachmentID {
				filtered = append(filtered, a)
			}
		}
		s.attachAdds = filtered
	} else if attachmentID > 0 {
		if s.attachDeletes == nil {
			s.attachDeletes = map[int64]bool{}
		}
		s.attachDeletes[attachmentID] = true
	}
	s.attachMu.Unlock()
	return s.ListQSLAttachments(entryID)
}

func (s *LogService) applyQSLAttachmentDraft(entryID int64) error {
	s.attachMu.Lock()
	deletes := make([]int64, 0, len(s.attachDeletes))
	for id := range s.attachDeletes {
		deletes = append(deletes, id)
	}
	adds := append([]pendingQSLAttachment(nil), s.attachAdds...)
	s.attachMu.Unlock()

	if len(deletes) == 0 && len(adds) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start attachment save: %w", err)
	}
	defer tx.Rollback()
	for _, id := range deletes {
		if _, err := tx.Exec(`DELETE FROM qsl_attachments WHERE id = ? AND logging_id = ?`, id, entryID); err != nil {
			return fmt.Errorf("delete QSL attachment: %w", err)
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, a := range adds {
		if _, err := tx.Exec(`INSERT INTO qsl_attachments(logging_id, name, data, created_at)
			VALUES(?, ?, ?, ?)`, entryID, a.Name, a.Data, now); err != nil {
			return fmt.Errorf("save QSL attachment: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("finish attachment save: %w", err)
	}
	s.attachMu.Lock()
	s.attachAdds = nil
	s.attachDeletes = map[int64]bool{}
	s.nextAttachTempID = -1
	s.attachMu.Unlock()
	return nil
}

func openExternalPath(path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", path)
	case "darwin":
		cmd = exec.Command("open", path)
	default:
		if opener, err := exec.LookPath("xdg-open"); err == nil {
			cmd = exec.Command(opener, path)
		} else if opener, err := exec.LookPath("gio"); err == nil {
			cmd = exec.Command(opener, "open", path)
		} else {
			return errors.New("could not find an application to open the attachment")
		}
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open attachment: %w", err)
	}
	return nil
}
