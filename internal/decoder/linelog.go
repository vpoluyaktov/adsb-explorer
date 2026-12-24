package decoder

import (
	"bytes"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	repeatEvery = 10 * time.Minute
	maxLine     = 1 << 10
	maxLines    = 200
)

var (
	// The decoder stamps some lines with strftime's "%c %Z" and two spaces.
	timestampPattern = regexp.MustCompile(`^\w{3} \w{3} [ \d]\d \d\d:\d\d:\d\d \d{4}(?: \S+)?  +`)
	serialPattern    = regexp.MustCompile(`\bSN: .*?( \(currently selected\)|\r?$)`)
)

// maskSerials hides the serial numbers in the decoder's device list.
func maskSerials(output string) string {
	lines := strings.Split(output, "\n")
	for i, line := range lines {
		lines[i] = serialPattern.ReplaceAllString(line, "SN: ***${1}")
	}
	return strings.Join(lines, "\n")
}

// lineLog writes decoder output to the log, each identical line at most once
// per repeatEvery, so that a retry loop does not fill it.
type lineLog struct {
	log *slog.Logger
	// watch, if set, sees every line, repeated or not.
	watch func(line string)

	mu      sync.Mutex
	partial []byte
	logged  map[string]time.Time
}

func newLineLog(log *slog.Logger) *lineLog {
	return &lineLog{log: log, logged: make(map[string]time.Time)}
}

// Write implements io.Writer.
func (l *lineLog) Write(data []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.partial = append(l.partial, data...)
	for {
		i := bytes.IndexByte(l.partial, '\n')
		if i < 0 && len(l.partial) <= maxLine {
			return len(data), nil
		}
		if i < 0 {
			i = maxLine
		}
		l.line(string(l.partial[:i]))
		l.partial = l.partial[min(i+1, len(l.partial)):]
	}
}

func (l *lineLog) flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.partial) > 0 {
		l.line(string(l.partial))
		l.partial = nil
	}
}

// line requires l.mu.
func (l *lineLog) line(text string) {
	if l.watch != nil {
		l.watch(text)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	text = maskSerials(text)
	if l.fresh(timestampPattern.ReplaceAllString(text, "")) {
		l.log.Info("decoder", "output", text)
	}
}

// fresh reports whether text is due to be logged and notes that it is.
func (l *lineLog) fresh(text string) bool {
	now := time.Now()
	if last, ok := l.logged[text]; ok && now.Sub(last) < repeatEvery {
		return false
	}
	if len(l.logged) >= maxLines {
		clear(l.logged)
	}
	l.logged[text] = now
	return true
}

// exit logs why the decoder ended, limited like its output.
func (l *lineLog) exit(err error, restartIn time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fresh("exit: " + err.Error()) {
		l.log.Warn("decoder exited", "error", err, "restart_in", restartIn)
	}
}
