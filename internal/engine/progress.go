package engine

import "time"

// progressInterval is the minimum time between two progress reports of one download stage.
const progressInterval = 500 * time.Millisecond

// Progress is the state of a running download. TotalBytes is zero when YouTube does not announce the sizes.
type Progress struct {
	Stage           string `json:"stage"`
	DownloadedBytes int64  `json:"downloaded_bytes"`
	TotalBytes      int64  `json:"total_bytes,omitempty"`
}

// meter counts the bytes written to every track and reports them.
type meter struct {
	Progress
	report func(Progress)
	last   time.Time
}

// newMeter prepares the download stage. Any unknown size makes the total unknown. A nil report disables the reports.
func newMeter(report func(Progress), sizes ...int64) *meter {
	m := &meter{Progress: Progress{Stage: "downloading"}, report: report}
	for _, size := range sizes {
		if size <= 0 {
			m.TotalBytes = 0
			break
		}
		m.TotalBytes += size
	}
	return m
}

// start reports the bytes that an earlier attempt wrote.
func (m *meter) start(written int64) {
	m.DownloadedBytes = written
	m.send()
}

// Write counts the bytes and reports them when the interval has passed.
func (m *meter) Write(data []byte) (int, error) {
	m.DownloadedBytes += int64(len(data))
	if time.Since(m.last) >= progressInterval {
		m.send()
	}
	return len(data), nil
}

// join starts the stage in which ffmpeg joins the tracks.
func (m *meter) join() {
	m.Stage = "joining"
	m.send()
}

// send reports the current state.
func (m *meter) send() {
	if m.report != nil {
		m.last = time.Now()
		m.report(m.Progress)
	}
}
