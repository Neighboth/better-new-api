package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestStudioHistoryRecoversOnlyTheTaskSavedForTheRequestedItem(t *testing.T) {
	for _, tc := range []struct {
		name       string
		query      string
		itemID     string
		wantTaskID string
		wantItems  int
	}{
		{name: "history does not guess from a same-model task", itemID: "pending-item", wantItems: 2},
		{name: "keyed lookup waits for its own submission", query: "?item_id=pending-item", itemID: "pending-item", wantItems: 1},
		{name: "keyed lookup returns the saved public task", query: "?item_id=submitted-item", itemID: "submitted-item", wantTaskID: "its-own-task", wantItems: 1},
		{name: "keyed lookup cannot reveal another users task", query: "?item_id=foreign-item", wantItems: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			require.NoError(t, db.AutoMigrate(&model.StudioItem{}, &model.Task{}, &model.VideoAsset{}))
			previousDB := model.DB
			model.DB = db
			t.Cleanup(func() {
				model.DB = previousDB
				assert.NoError(t, sqlDB.Close())
			})
			now := time.Now().Unix()
			require.NoError(t, model.UpsertStudioItem(42, "pending-item", `{"id":"pending-item","mode":"video","status":"pending","settings":{"model":"video-model"}}`, now))
			require.NoError(t, model.UpsertStudioItem(42, "submitted-item", `{"id":"submitted-item","mode":"video","status":"pending","taskId":"its-own-task"}`, now))
			require.NoError(t, model.UpsertStudioItem(99, "foreign-item", `{"id":"foreign-item","taskId":"another-users-task"}`, now))
			require.NoError(t, db.Create(&model.Task{
				UserId: 42, TaskID: "unrelated-task", Platform: "aepi", CreatedAt: now,
				Status:      model.TaskStatusSuccess,
				Properties:  model.Properties{OriginModelName: "video-model"},
				PrivateData: model.TaskPrivateData{ResultURL: "https://example.com/unrelated.mp4"},
			}).Error)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Set("id", 42)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/studio/items"+tc.query, nil)
			GetStudioItems(c)
			require.Equal(t, http.StatusOK, w.Code)
			var response struct {
				Success bool `json:"success"`
				Data    struct {
					Items []struct {
						ItemID  string `json:"item_id"`
						Payload struct {
							TaskID string `json:"taskId"`
						} `json:"payload"`
					} `json:"items"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
			require.True(t, response.Success)
			require.Len(t, response.Data.Items, tc.wantItems)
			found := false
			for _, item := range response.Data.Items {
				if item.ItemID == tc.itemID {
					found = true
					assert.Equal(t, tc.wantTaskID, item.Payload.TaskID)
				}
			}
			assert.Equal(t, tc.wantItems > 0, found)
			assert.NotContains(t, w.Body.String(), "unrelated.mp4")
		})
	}
}
