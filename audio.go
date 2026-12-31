package main

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// QSLAAudioInfo describes whether the logging form has an audio clip, including
// any staged attach or delete action.
type QSLAAudioInfo struct {
	Chosen   bool `json:"chosen"`
	HasAudio bool `json:"hasAudio"`
}

// QSLAAudioPlayback contains a data URL ready for the webview audio player.
type QSLAAudioPlayback struct {
	DataURL string `json:"dataUrl"`
}

func audioMimeType(data []byte, name string) string {
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE" {
		return "audio/wav"
	}
	if len(data) >= 4 && string(data[:4]) == "OggS" {
		return "audio/ogg"
	}
	if len(data) >= 4 && string(data[:4]) == "fLaC" {
		return "audio/flac"
	}
	if bytes.HasPrefix(data, []byte("ID3")) || (len(data) >= 2 && data[0] == 0xff && data[1]&0xe0 == 0xe0) {
		return "audio/mpeg"
	}
	if len(data) >= 12 && string(data[4:8]) == "ftyp" {
		return "audio/mp4"
	}
	if ext := strings.ToLower(filepath.Ext(name)); ext != "" {
		switch ext {
		case ".mp3":
			return "audio/mpeg"
		case ".wav":
			return "audio/wav"
		case ".ogg", ".oga":
			return "audio/ogg"
		case ".flac":
			return "audio/flac"
		case ".m4a", ".aac":
			return "audio/mp4"
		case ".opus":
			return "audio/ogg"
		}
	}
	if mime := http.DetectContentType(data); strings.HasPrefix(mime, "audio/") {
		return mime
	}
	return "audio/mpeg"
}

func (s *LogService) ResetQSLAAudioDraft() error {
	s.audioMu.Lock()
	s.audioPending = nil
	s.audioPendingSet = false
	s.audioDelete = false
	s.audioName = ""
	s.audioMu.Unlock()
	return nil
}

func (s *LogService) audioFromDB(id int64) ([]byte, error) {
	if id <= 0 {
		return nil, nil
	}
	var data []byte
	err := s.db.QueryRow(`SELECT qsl_audio_attach FROM loggings WHERE id = ?`, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read audio attachment: %w", err)
	}
	return data, nil
}

func (s *LogService) currentAudio(id int64) (string, []byte, error) {
	s.audioMu.Lock()
	if s.audioPendingSet {
		data := append([]byte(nil), s.audioPending...)
		name := s.audioName
		s.audioMu.Unlock()
		return name, data, nil
	}
	deleted := s.audioDelete
	s.audioMu.Unlock()
	if deleted {
		return "", nil, nil
	}
	data, err := s.audioFromDB(id)
	return "", data, err
}

// GetQSLAAudioInfo returns the audio attachment state for the logging form.
func (s *LogService) GetQSLAAudioInfo(entryID int64) (QSLAAudioInfo, error) {
	_, data, err := s.currentAudio(entryID)
	if err != nil {
		return QSLAAudioInfo{}, err
	}
	return QSLAAudioInfo{HasAudio: len(data) > 0}, nil
}

// ChooseQSLAAudioFile lets the user pick an audio clip; it is staged until the
// logging form is saved.
func (s *LogService) ChooseQSLAAudioFile() (QSLAAudioInfo, error) {
	path, err := chooseFile("Choose Audio Clip", s.currentSettings().AudioLoadLocation, nil, "addlogging")
	if err != nil {
		return QSLAAudioInfo{}, err
	}
	if strings.TrimSpace(path) == "" {
		return QSLAAudioInfo{Chosen: false}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return QSLAAudioInfo{}, fmt.Errorf("read audio clip: %w", err)
	}
	if len(data) == 0 {
		return QSLAAudioInfo{}, errors.New("the selected audio file is empty")
	}
	s.audioMu.Lock()
	s.audioPending = append([]byte(nil), data...)
	s.audioPendingSet = true
	s.audioDelete = false
	s.audioName = filepath.Base(path)
	s.audioMu.Unlock()
	return QSLAAudioInfo{Chosen: true, HasAudio: true}, nil
}

// GetQSLAAudioPlayback returns the audio clip as a data URL for the player.
func (s *LogService) GetQSLAAudioPlayback(entryID int64) (QSLAAudioPlayback, error) {
	name, data, err := s.currentAudio(entryID)
	if err != nil {
		return QSLAAudioPlayback{}, err
	}
	if len(data) == 0 {
		return QSLAAudioPlayback{}, errors.New("there is no audio clip to play")
	}
	mime := audioMimeType(data, name)
	return QSLAAudioPlayback{
		DataURL: "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data),
	}, nil
}

// DeleteQSLAAudio marks the audio clip for removal when the logging form is
// saved.
func (s *LogService) DeleteQSLAAudio(entryID int64) (QSLAAudioInfo, error) {
	s.audioMu.Lock()
	s.audioPending = nil
	s.audioPendingSet = false
	s.audioDelete = true
	s.audioName = ""
	s.audioMu.Unlock()
	return QSLAAudioInfo{HasAudio: false}, nil
}

func (s *LogService) pendingAudioForSave() (int, []byte) {
	s.audioMu.Lock()
	defer s.audioMu.Unlock()
	if s.audioPendingSet {
		return 1, append([]byte(nil), s.audioPending...)
	}
	if s.audioDelete {
		return 2, nil
	}
	return 0, nil
}

func (s *LogService) clearAudioDraft() {
	s.audioMu.Lock()
	s.audioPending = nil
	s.audioPendingSet = false
	s.audioDelete = false
	s.audioName = ""
	s.audioMu.Unlock()
}
