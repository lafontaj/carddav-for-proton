// Package control lets a window drive a running service: the service
// answers requests on a local channel, and the window sends them through
// Client. The requests and answers are JSON over HTTP; the channel itself
// (a Unix socket on Linux) is chosen by the program.
package control

import (
	"fmt"
	"sync"
	"time"
)

// LogLine is one note of the service.
type LogLine struct {
	Seq  int64     `json:"seq"`
	Time time.Time `json:"time"`
	Text string    `json:"text"`
}

// LogBuffer keeps the last notes of the service, for the window to show.
type LogBuffer struct {
	mu    sync.Mutex
	size  int
	lines []LogLine
	next  int64
	start time.Time
}

// NewLogBuffer keeps at most size lines.
func NewLogBuffer(size int) *LogBuffer {
	if size <= 0 {
		size = 1
	}
	return &LogBuffer{size: size, next: 1, start: time.Now()}
}

// Started is when the buffer, and so the service holding it, started.
// The window tells a restarted service, whose notes are numbered from 1
// again, by this time.
func (b *LogBuffer) Started() time.Time { return b.start }

// Printf adds a note, with the same arguments as fmt.Printf.
func (b *LogBuffer) Printf(format string, args ...any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lines = append(b.lines, LogLine{Seq: b.next, Time: time.Now(), Text: fmt.Sprintf(format, args...)})
	b.next++
	if len(b.lines) > b.size {
		b.lines = append(b.lines[:0:0], b.lines[len(b.lines)-b.size:]...)
	}
}

// After returns the notes numbered above seq, oldest first.
func (b *LogBuffer) After(seq int64) []LogLine {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []LogLine
	for _, l := range b.lines {
		if l.Seq > seq {
			out = append(out, l)
		}
	}
	return out
}
