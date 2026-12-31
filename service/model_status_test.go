package service

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOfficialStatusSelectionAllowsOnlyCatalogIdentifiers(t *testing.T) {
	assert.NoError(t, ValidateOfficialStatusSelection("", ""))
	assert.NoError(t, ValidateOfficialStatusSelection("claude", "k8w3r06qmzrp"))
	assert.Error(t, ValidateOfficialStatusSelection("http://169.254.169.254", "x"))
	assert.Error(t, ValidateOfficialStatusSelection("claude", "https://evil.example/x"))
	assert.Error(t, ValidateOfficialStatusSelection("unknown", "component"))
	assert.Error(t, ValidateOfficialStatusSelection("deepseek", ""))
}

func TestStatuspageIncidentsProduceHourlyIncidentFreeAvailability(t *testing.T) {
	body := []byte(`{"incidents":[
		{"id":"a","started_at":"2026-12-30T10:10:00Z","resolved_at":"2026-12-30T10:40:00Z","components":[{"id":"api"}]},
		{"id":"b","started_at":"2026-12-30T11:00:00Z","resolved_at":"2026-12-30T12:00:00Z","components":[{"id":"other"}]},
		{"id":"c","started_at":"2026-12-30T12:00:00Z","resolved_at":"2026-12-30T13:00:00Z","components":[{"id":"api"}]}
	]}`)
	history, err := parseStatuspageIncidents(body, "api")
	require.NoError(t, err)
	intervals := history.incidents
	require.Len(t, intervals, 2)

	hour := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC).Unix()
	assert.Equal(t, int64(1800), impactedSeconds(intervals, hour, hour+3600))
	assert.Equal(t, int64(3600), impactedSeconds(intervals, hour+7200, hour+10800))
	assert.Equal(t, int64(0), impactedSeconds(intervals, hour+3600, hour+7200))
}

func TestOfficialIncidentUnionPreservesActiveIncident(t *testing.T) {
	for _, intervals := range [][]statusInterval{
		{{start: 110}, {start: 120, end: 130}},
		{{start: 110, end: 140}, {start: 130}},
	} {
		assert.Equal(t, int64(90), impactedSeconds(mergeStatusIntervals(intervals), 100, 200))
	}
}

func TestOfficialStatusLimitsAvailabilityToObservedTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const base = "https://status.claude.com/api/v2/"
		// Anchor both cached responses midway through an hour, with an ongoing
		// incident starting halfway through the observed half-hour.
		time.Sleep(30 * time.Minute) // Advance only the virtual clock.
		observed := time.Now().UTC()
		until := observed.Add(officialStatusCacheTTL)
		begin := observed.Add(-15 * time.Minute).Format(time.RFC3339)
		previous := officialStatusCache
		t.Cleanup(func() { officialStatusCache = previous })
		officialStatusCache = map[string]statusCacheEntry{
			base + "summary.json":   {body: []byte(`{"components":[{"id":"api","name":"API"}]}`), expiresAt: until},
			base + "incidents.json": {body: []byte(`{"incidents":[{"started_at":"` + begin + `","components":[{"id":"api"}]}]}`), expiresAt: until},
		}
		result, err := GetOfficialStatus(context.Background(), "claude", "api", 2)
		require.NoError(t, err)
		require.Len(t, result.Series, 2)
		assert.Equal(t, observed.Truncate(time.Hour).Unix(), result.Series[1].Ts)
		require.NotNil(t, result.Series[1].Availability)
		assert.InDelta(t, 50, *result.Series[1].Availability, 0.001)
		officialStatusCache[base+"incidents.json"] = statusCacheEntry{body: []byte(`{"incidents":[{"created_at":"` + begin + `"}]}`), expiresAt: until}
		result, err = GetOfficialStatus(context.Background(), "claude", "api", 2)
		require.NoError(t, err)
		require.Len(t, result.Series, 2)
		assert.Nil(t, result.Series[1].Availability, "an unattributed incident does not imply a healthy component")
		assert.Equal(t, "unknown", result.CurrentStatus)
	})
}

func TestStatuspageRetroactiveReportsOnlyInvalidateTheirOwnHours(t *testing.T) {
	body := []byte(`{"incidents":[
		{"created_at":"2026-12-14T22:28:52Z","resolved_at":"2026-12-14T22:09:51Z","incident_updates":[{"display_at":"2026-12-14T21:35:52Z"}]},
		{"created_at":"2026-12-15T07:00:00Z","started_at":"2026-12-15T18:01:20Z","resolved_at":"2026-12-15T07:00:00Z","components":[{"id":"api"}]},
		{"started_at":"2026-12-16T07:00:00Z","resolved_at":"2026-12-16T07:30:00Z","components":[{"id":"api"}]}
	]}`)
	history, err := parseStatuspageIncidents(body, "api")
	require.NoError(t, err)
	start := time.Date(2026, 12, 14, 21, 0, 0, 0, time.UTC).Unix()
	assert.Positive(t, impactedSeconds(history.unknown, start, start+3600))
	assert.Positive(t, impactedSeconds(history.unknown, start+3600, start+7200))
	assert.Zero(t, impactedSeconds(history.unknown, start+7200, start+10800))
	assert.Positive(t, impactedSeconds(history.unknown, start+10*3600, start+11*3600))
	assert.Equal(t, int64(1800), impactedSeconds(history.incidents, start, start+48*3600))
	other, err := parseStatuspageIncidents(body, "other")
	require.NoError(t, err)
	assert.Zero(t, impactedSeconds(other.unknown, start+10*3600, start+11*3600))
}

func TestOfficialStatusMissingPublicationIsNotAnIncidentFreeHour(t *testing.T) {
	_, err := parseStatuspageIncidents([]byte(`{}`), "api")
	assert.Error(t, err)
	_, err = parseFlashdutyImpacts([]byte(`{"initialData":{"page":{}}}`), "api")
	assert.Error(t, err)
	_, err = parseStatuspageIncidents([]byte(`{"incidents":[{"started_at":"invalid","components":[{"id":"api"}]}]}`), "api")
	assert.Error(t, err)
}

func TestFlashdutyRSCComponentsAndImpactsParseWithoutURLConfiguration(t *testing.T) {
	html := []byte(`<html><script>self.__next_f.push([1,"{\"initialPageConfig\":{\"components\":[{\"component_id\":\"c1\",\"name\":\"V4 Pro\",\"description\":\"API\"}]}}"])</script><script>self.__next_f.push([1,"{\"initialData\":{\"component_impacts\":[{\"component_id\":\"c1\",\"start_at_seconds\":1000,\"end_at_seconds\":1900,\"status\":\"degraded\"}],\"component_uptimes\":[{\"component_id\":\"c1\",\"uptime\":99.75}]}}"])</script></html>`)
	components, err := parseFlashdutyComponents(html)
	require.NoError(t, err)
	require.Len(t, components, 1)
	assert.Equal(t, "c1", components[0].ID)
	require.NotNil(t, components[0].Uptime)
	assert.InDelta(t, 99.75, *components[0].Uptime, 0.001)

	intervals, err := parseFlashdutyImpacts(html, "c1")
	require.NoError(t, err)
	require.Equal(t, []statusInterval{{start: 1000, end: 1900}}, intervals)
}

func TestFlashdutyParserAcceptsEscapedRSCChunks(t *testing.T) {
	html := []byte(`self.__next_f.push([1,"{\"initialData\":{\"component_impacts\":[{\"component_id\":\"c2\",\"start_at_seconds\":5,\"end_at_seconds\":7}]}}"])`)
	intervals, err := parseFlashdutyImpacts(html, "c2")
	require.NoError(t, err)
	assert.Equal(t, []statusInterval{{start: 5, end: 7}}, intervals)
}
