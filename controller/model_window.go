package controller

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
)

func relayWindows(c *gin.Context, info *relaycommon.RelayInfo) []setting.ModelWindowRule {
	if common.GetContextKeyBool(c, constant.ContextKeyFreeInternalRequest) {
		return nil
	}
	return setting.ModelWindowsFor(info.UserGroup, service.ParseModelTags(info.OriginModelName).Base)
}

func reserveRelayWindows(c *gin.Context, info *relaycommon.RelayInfo, rules []setting.ModelWindowRule, input, output int) (*model.ModelWindowHold, *types.NewAPIError) {
	hold, err := model.ReserveModelWindows(info.UserId, rules, input, output, time.Now().Unix())
	if err == nil {
		return hold, nil
	}
	var hit *model.WindowLimitError
	if errors.As(err, &hit) {
		c.Header("Retry-After", strconv.FormatInt(hit.RetryAfter, 10))
		return nil, types.NewErrorWithStatusCode(hit, "model_window_exceeded", http.StatusTooManyRequests, types.ErrOptionWithSkipRetry())
	}
	logger.LogError(c, "model window reservation: "+err.Error())
	return nil, types.NewErrorWithStatusCode(errors.New("model quota unavailable"), "model_window_unavailable", http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
}

func finishRelayWindows(c *gin.Context, hold *model.ModelWindowHold, success bool) {
	if hold == nil {
		return
	}
	value, _ := c.Get(service.WindowUsageKey)
	usage, _ := value.(*model.WindowUsage)
	if err := hold.Finish(success, usage); err != nil {
		logger.LogError(c, "model window settlement: "+err.Error())
	}
}
