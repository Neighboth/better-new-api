package service

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// StoreDiscordImage keeps an anonymous result in the durable file journal, even
// though Discord receives an attachment rather than a publicly accessible URL.
func StoreDiscordImage(media *model.DiscordMedia, data []byte, ext string) error {
	if media == nil || media.Kind != "image" || media.SiteUserID != 0 || len(data) == 0 {
		return model.ErrDiscordMediaUnavailable
	}
	switch ext {
	case ".png", ".jpg", ".webp", ".gif":
	default:
		return model.ErrDiscordMediaUnavailable
	}
	path := filepath.Join("uploads", "discord", media.ID, "image"+ext)
	return model.WithDiscordMediaFiles(media.ID, []string{path}, func() error {
		if err := checkDiscordMediaFilePath(path); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		n, writeErr := file.Write(data)
		if writeErr == nil && n != len(data) {
			writeErr = io.ErrShortWrite
		}
		if writeErr == nil {
			writeErr = file.Sync()
		}
		return errors.Join(writeErr, file.Close())
	})
}

// Refuse symlinked parents even if their target is elsewhere inside uploads.
// OpenRoot additionally confines the actual remove against path replacement.
func checkDiscordMediaFilePath(path string) error {
	if !filepath.IsLocal(path) {
		return model.ErrDiscordMediaUnavailable
	}
	current := "."
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return model.ErrDiscordMediaUnavailable
		}
	}
	return nil
}

// JournalDiscordTaskCache records proxy-watermark files before the controller
// creates them. Non-Discord tasks are a no-op.
func JournalDiscordTaskCache(task *model.Task, cachePath string) error {
	if task == nil || task.PrivateData.DiscordMediaID == "" || cachePath == "" {
		return nil
	}
	return model.JournalDiscordMediaFiles(task.PrivateData.DiscordMediaID, []string{
		cachePath,
		cachePath + ".tmp",
		cachePath + ".tmp.wm.mp4",
	})
}

func discordMediaIDForVideoTask(taskID string, userID int) string {
	if model.DB == nil || taskID == "" || userID <= 0 || !model.DB.Migrator().HasTable(&model.DiscordMedia{}) {
		return ""
	}
	var media model.DiscordMedia
	if err := model.DB.Select("id").Where("task_id = ? AND billing_user_id = ?", taskID, userID).First(&media).Error; err != nil {
		return ""
	}
	return media.ID
}

var discordMediaSweepOnce sync.Once

// StartDiscordMediaExpirySweeper is independent of page visits and bot login.
// Call once after the DiscordMedia/DiscordMediaFile migrations have completed.
func StartDiscordMediaExpirySweeper() {
	discordMediaSweepOnce.Do(func() {
		go func() {
			for {
				SweepDiscordMedia(time.Now().Unix())
				time.Sleep(time.Hour)
			}
		}()
	})
}

func SweepDiscordMedia(now int64) {
	if model.DB == nil || !model.DB.Migrator().HasTable(&model.DiscordMedia{}) {
		return
	}
	after := ""
	for {
		rows, err := model.ExpiredDiscordMedia(now, after)
		if err != nil {
			common.SysError("discord media expiry query failed: " + err.Error())
			return
		}
		if len(rows) == 0 {
			return
		}
		for _, media := range rows {
			after = media.ID
			err := model.CleanupDiscordMedia(media.ID, now, func(path string) error {
				if err := checkDiscordMediaFilePath(path); err != nil {
					return err
				}
				root, err := os.OpenRoot(".")
				if err != nil {
					return err
				}
				defer root.Close()
				err = root.Remove(path)
				if os.IsNotExist(err) {
					return nil
				}
				return err
			})
			if err != nil && !errors.Is(err, model.ErrDiscordMediaReferenced) && !errors.Is(err, model.ErrDiscordMediaUnavailable) {
				common.SysError("discord media expiry retry pending: " + media.ID + ": " + err.Error())
			}
		}
	}
}
