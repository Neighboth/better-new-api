package model

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
)

type ManagedFile struct {
	Id            int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Path          string `json:"path" gorm:"type:varchar(512);not null;uniqueIndex"` // Relative path, e.g. "deneme.html" or "docs/config.json"
	Name          string `json:"name" gorm:"type:varchar(255);not null"`
	IsDir         bool   `json:"is_dir" gorm:"not null;default:false"`
	Size          int64  `json:"size" gorm:"not null;default:0"`
	Content       []byte `json:"-" gorm:"type:longblob"`                             // File raw content backup in database
	Password      string `json:"password" gorm:"type:varchar(255);default:''"`
	EnableCaptcha bool   `json:"enable_captcha" gorm:"not null;default:false"`
	CreatedAt     int64  `json:"created_at" gorm:"index"`
	UpdatedAt     int64  `json:"updated_at" gorm:"index"`
}

func initManagedFileDB() {
	_ = DB.AutoMigrate(&ManagedFile{})
}

func CleanupOrphanUploadFiles() {
	if DB == nil {
		return
	}

	var activeAvatars []string
	DB.Model(&User{}).Where("avatar_url LIKE '/uploads/%' OR avatar_url LIKE 'uploads/%'").Pluck("avatar_url", &activeAvatars)

	var activeVendorLogos []string
	DB.Model(&Vendor{}).Where("icon LIKE '/uploads/%' OR icon LIKE 'uploads/%'").Pluck("icon", &activeVendorLogos)

	activeMap := make(map[string]bool, len(activeAvatars)+len(activeVendorLogos))
	for _, a := range activeAvatars {
		activeMap[strings.TrimPrefix(a, "/")] = true
	}
	for _, v := range activeVendorLogos {
		activeMap[strings.TrimPrefix(v, "/")] = true
	}

	common.OptionMapRWMutex.RLock()
	customAdsRaw := common.OptionMap["CustomAds"]
	common.OptionMapRWMutex.RUnlock()
	if customAdsRaw != "" {
		var ads []struct {
			Image       string            `json:"image"`
			Images      map[string]string `json:"images"`
			PopupImages map[string]string `json:"popup_images"`
		}
		if err := common.UnmarshalJsonStr(customAdsRaw, &ads); err == nil {
			for _, ad := range ads {
				addUploadReference := func(v string) {
					v = strings.TrimPrefix(v, "/")
					if strings.HasPrefix(v, "uploads/ads/") {
						activeMap[v] = true
					}
				}
				addUploadReference(ad.Image)
				for _, img := range ad.Images {
					addUploadReference(img)
				}
				for _, img := range ad.PopupImages {
					addUploadReference(img)
				}
			}
		}
	}

	// Never select the content LONGBLOB column: iterate id+path in bounded keyset
	// batches so startup cleanup stays O(batch) memory even on huge tables.
	const batchSize = 500
	lastID := 0
	for {
		var files []struct {
			Id   int
			Path string
		}
		err := DB.Model(&ManagedFile{}).
			Select("id", "path").
			Where("id > ? AND path LIKE 'uploads/%' AND is_dir = ?", lastID, false).
			Order("id ASC").
			Limit(batchSize).
			Find(&files).Error
		if err != nil || len(files) == 0 {
			break
		}
		var orphanIDs []int
		for _, f := range files {
			if f.Id > lastID {
				lastID = f.Id
			}
			if !activeMap[strings.TrimPrefix(f.Path, "/")] {
				orphanIDs = append(orphanIDs, f.Id)
			}
		}
		if len(orphanIDs) > 0 {
			_ = DB.Where("id IN ?", orphanIDs).Delete(&ManagedFile{}).Error
		}
		if len(files) < batchSize {
			break
		}
	}
}
