package winprint

import "testing"

func TestParseSpoolJobsArray(t *testing.T) {
	got := ParseSpoolJobs([]byte(`[{"Id":4,"UserName":"SYSTEM","JobStatus":16},{"Id":5,"UserName":"anna","JobStatus":0}]`))
	if len(got) != 2 || got[0].ID != 4 || got[0].User != "SYSTEM" || got[0].Status != 16 || got[1].ID != 5 {
		t.Fatalf("got %+v", got)
	}
}

func TestParseSpoolJobsSingleAndEmpty(t *testing.T) {
	if got := ParseSpoolJobs([]byte(`{"Id":9,"UserName":"SYSTEM","JobStatus":8}`)); len(got) != 1 || got[0].ID != 9 {
		t.Fatalf("single: %+v", got)
	}
	for _, in := range []string{"", "  \r\n", "null", "garbage"} {
		if got := ParseSpoolJobs([]byte(in)); len(got) != 0 {
			t.Fatalf("%q: %+v", in, got)
		}
	}
}

func TestJobFailed(t *testing.T) {
	for _, s := range []uint32{2, 32, 64, 512, 1024, 16 | 64} {
		if !JobFailed(s) {
			t.Errorf("status %d should be failed", s)
		}
	}
	for _, s := range []uint32{0, 8, 16, 128, 4096, 8192} {
		if JobFailed(s) {
			t.Errorf("status %d should not be failed", s)
		}
	}
}

func TestOurNewJobs(t *testing.T) {
	before := map[int]bool{1: true}
	all := []SpoolJob{{ID: 1, User: "SYSTEM"}, {ID: 2, User: "system"}, {ID: 3, User: "anna"}}
	got := OurNewJobs(before, all, []string{"SYSTEM"})
	if len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("got %+v", got)
	}
}
