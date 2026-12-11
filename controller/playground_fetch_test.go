package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestPlaygroundFetchExplicitRenderDoesNotFallBackWithoutIsolation(t *testing.T) {
	t.Setenv("WEBPAGE_RENDERER_IMAGE", "")
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/playground/fetch-webpage", strings.NewReader(`{"url":"https://safe.example/","render":true}`))
	c.Request.Header.Set("Content-Type", "application/json")
	PlaygroundFetchWebpage(c)
	assert.Equal(t, http.StatusServiceUnavailable, response.Code)
	assert.Contains(t, response.Body.String(), "isolated webpage renderer")
}

func TestPlaygroundFetchRejectsOversizedInputBeforeFetching(t *testing.T) {
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/playground/fetch-webpage", strings.NewReader(`{"url":"https://safe.example/`+strings.Repeat("x", 16384)+`"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	PlaygroundFetchWebpage(c)
	assert.Equal(t, http.StatusBadRequest, response.Code)
}
