package operation_setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSandboxBandwidthUnitsAndBounds(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value int
		unit  string
		want  int64
	}{
		{"kibibytes", 512, "KiB/s", 512 * 1024},
		{"mebibytes", 2, "MiB/s", 2 * 1024 * 1024},
		{"maximum", 1024, "MiB/s", 1024 * 1024 * 1024},
		{"gigibyte", 1, "GiB/s", 1 << 30},
		{"kilobits", 9, "kbps", 1125},
		{"megabits", 10, "Mbps", 1250000},
		{"gigabits", 8, "Gbps", 1000000000},
		{"kilobytes", 2, "kB/s", 2000},
		{"megabytes", 10, "MB/s", 10000000},
		{"gigabytes", 1, "GB/s", 1000000000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SandboxBandwidthBytesPerSecond(tc.value, tc.unit)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
	for _, tc := range []struct {
		value int
		unit  string
	}{
		{0, "KiB/s"}, {-1, "KiB/s"}, {1025, "MiB/s"}, {1, "mbps"}, {int(^uint(0) >> 1), "MiB/s"},
		{8, "kbps"}, {1, "kB/s"}, {9, "Gbps"}, {8590, "Mbps"}, {1074, "MB/s"}, {int(^uint(0) >> 1), "GB/s"},
	} {
		_, err := SandboxBandwidthBytesPerSecond(tc.value, tc.unit)
		assert.Error(t, err)
	}
}

func TestSandboxBandwidthInvalidStoredValuesUseBoundedDefaults(t *testing.T) {
	s := PlaygroundSetting{CodeExecUploadBandwidthValue: -1, CodeExecDownloadBandwidthValue: 3, CodeExecDownloadBandwidthUnit: "MiB/s"}
	upload, download := s.CodeExecBandwidthLimits()
	assert.EqualValues(t, 1024*1024, upload)
	assert.EqualValues(t, 3*1024*1024, download)
}
