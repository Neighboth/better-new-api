package setting

import (
	"fmt"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
)

var modelConcurrency = struct {
	sync.RWMutex
	groups map[string]int
}{groups: map[string]int{}}

func CheckModelRequestConcurrencyGroup(raw string) error {
	var groups map[string]*int
	if err := common.UnmarshalJsonStr(raw, &groups); err != nil {
		return err
	}
	if groups == nil {
		return fmt.Errorf("group concurrency limits must be a JSON object")
	}
	for group, limit := range groups {
		if strings.TrimSpace(group) == "" || len(group) > 191 || limit == nil || *limit < 0 || *limit > 100000 {
			return fmt.Errorf("group concurrency limits require a group name and an integer from 0 to 100000")
		}
	}
	return nil
}

func UpdateModelRequestConcurrencyGroup(raw string) error {
	if err := CheckModelRequestConcurrencyGroup(raw); err != nil {
		return err
	}
	var groups map[string]int
	if err := common.UnmarshalJsonStr(raw, &groups); err != nil {
		return err
	}
	modelConcurrency.Lock()
	modelConcurrency.groups = groups
	modelConcurrency.Unlock()
	return nil
}

func ModelRequestConcurrencyGroup2JSONString() string {
	modelConcurrency.RLock()
	defer modelConcurrency.RUnlock()
	data, _ := common.Marshal(modelConcurrency.groups)
	return string(data)
}

func GetGroupConcurrencyLimit(group string) int {
	modelConcurrency.RLock()
	defer modelConcurrency.RUnlock()
	return modelConcurrency.groups[group]
}
