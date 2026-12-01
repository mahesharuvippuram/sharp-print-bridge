package winprint

import (
	"bytes"
	"encoding/json"
	"strings"
)

// SpoolJob is one entry from Get-PrintJob.
type SpoolJob struct {
	ID     int    `json:"Id"`
	User   string `json:"UserName"`
	Status uint32 `json:"JobStatus"`
}

// JobStatus flags (MSFT_PrintJob.JobStatus) that mean the job is stuck.
const (
	jsError            = 2
	jsOffline          = 32
	jsPaperOut         = 64
	jsBlocked          = 512
	jsUserIntervention = 1024
	failedMask         = jsError | jsOffline | jsPaperOut | jsBlocked | jsUserIntervention
)

func JobFailed(status uint32) bool { return status&failedMask != 0 }

// ParseSpoolJobs reads `Get-PrintJob | ConvertTo-Json`, which yields an array,
// a single object, or nothing.
func ParseSpoolJobs(b []byte) []SpoolJob {
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return nil
	}
	var many []SpoolJob
	if json.Unmarshal(b, &many) == nil {
		return many
	}
	var one SpoolJob
	if json.Unmarshal(b, &one) == nil && one.ID != 0 {
		return []SpoolJob{one}
	}
	return nil
}

// OurNewJobs returns jobs that were not queued before we printed and that
// belong to one of our user names (case-insensitive).
func OurNewJobs(before map[int]bool, all []SpoolJob, users []string) []SpoolJob {
	var out []SpoolJob
	for _, j := range all {
		if before[j.ID] {
			continue
		}
		for _, u := range users {
			if u != "" && strings.EqualFold(j.User, u) {
				out = append(out, j)
				break
			}
		}
	}
	return out
}
