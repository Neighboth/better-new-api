package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGuestDonationOrdersAreCookieScopedAndRecoveryIsReadOnly(t *testing.T) {
	db := setupVerifiedControllerDB(t)
	guest := strings.Repeat("a", 64)
	request := uuid.NewString()
	order := model.PaymentOrder{ID: uuid.NewString(), CreatorKey: common.Sha256([]byte("guest:" + guest + ":" + request)), UserID: 0, GuestKey: guest, Purpose: model.PaymentPurposeDonation, Status: "pending"}
	require.NoError(t, db.Create(&order).Error)
	for _, key := range []string{guest, strings.Repeat("b", 64)} {
		for _, recovery := range []bool{false, true} {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Set("donation_guest_key", key)
			id := order.ID
			if recovery {
				id = request
			}
			c.Params = gin.Params{{Key: "id", Value: id}}
			c.Request = httptest.NewRequest(http.MethodGet, "/payments", nil)
			if recovery {
				GetPaymentOrderByRequest(c)
			} else {
				GetPaymentOrder(c)
			}
			if key == guest {
				assert.Equal(t, http.StatusOK, w.Code)
			} else {
				assert.Equal(t, http.StatusNotFound, w.Code)
			}
			assert.NotContains(t, w.Body.String(), guest)
		}
	}
	var count int64
	require.NoError(t, db.Model(&model.PaymentOrder{}).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}
func TestGuestDonationAccessRequiresSameSiteOriginForWrites(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, origin := range []string{"https://evil.example", "https://gateway.example"} {
		r := gin.New()
		r.Use(GuestDonationAccess())
		r.POST("/", func(c *gin.Context) { c.Status(204) })
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "https://gateway.example/", strings.NewReader("{}"))
		req.Header.Set("Origin", origin)
		req.AddCookie(&http.Cookie{Name: "donation_guest", Value: strings.Repeat("a", 64)})
		r.ServeHTTP(w, req)
		if origin == "https://evil.example" {
			assert.Equal(t, 403, w.Code)
		} else {
			assert.Equal(t, 204, w.Code)
		}
	}
}
