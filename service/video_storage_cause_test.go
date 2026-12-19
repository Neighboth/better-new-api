package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestVideoStorageCauseClassNeverLeaksSignedURLs(t *testing.T) {
	signed := &url.Error{Op: "Get", URL: "https://media.example/result.mp4?secret=token", Err: context.DeadlineExceeded}
	assert.Equal(t, "timeout", videoStorageCauseClass("download", signed))
	assert.NotContains(t, fmt.Sprint(videoStorageCauseClass("download", signed)), "secret")
	permission := &os.PathError{Op: "open", Path: "uploads/videos/x.part", Err: fs.ErrPermission}
	assert.Equal(t, "permission_denied", videoStorageCauseClass("disk", permission))
	assert.Equal(t, "none", videoStorageCauseClass("download", nil))
	assert.Equal(t, "other", videoStorageCauseClass("download", errors.New("secret url https://media.example/?token=abc")))
}
