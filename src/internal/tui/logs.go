package tui

import (
	"bufio"
	"context"
	"io"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/pkg/stdcopy"
	"swarmgo/internal/dockerx"
	"swarmgo/internal/theme"
)

// logTailLines is the history shown when the viewer opens.
const logTailLines = 100

// maxLogLines caps the viewer ring buffer.
const maxLogLines = 5000

// logChunk carries streamed lines, a failure, or the stream end.
type logChunk struct {
	lines  []string
	err    error
	closed bool
}

// LogViewer follows one service's logs like `docker service logs -f`.
type LogViewer struct {
	svcName string
	lines   []string
	offset  int // wrapped rows hidden below the viewport (0 = live tail)
	follow  bool
	height  int
	width   int
	err     error
	done    bool
	ch      <-chan logChunk
	cancel  context.CancelFunc

	// Done is set when the user closes the viewer.
	Done bool
}

// NewLogViewer opens the stream and returns the viewer plus its first wait.
func NewLogViewer(docker *dockerx.Client, svcName, svcID string) (*LogViewer, tea.Cmd) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan logChunk, 8)
	v := &LogViewer{svcName: svcName, ch: ch, cancel: cancel, follow: true, height: 10}
	go streamServiceLogs(ctx, docker, svcID, ch)
	return v, waitLogChunk(ch)
}

// Close stops the stream; pending goroutines exit on their own.
func (v *LogViewer) Close() {
	if v.cancel != nil {
		v.cancel()
		v.cancel = nil
	}
}

func waitLogChunk(ch <-chan logChunk) tea.Cmd {
	return func() tea.Msg {
		m, ok := <-ch
		if !ok {
			return logChunk{closed: true}
		}
		return m
	}
}

// streamServiceLogs demultiplexes the log stream and forwards line batches.
func streamServiceLogs(ctx context.Context, docker *dockerx.Client, id string, ch chan<- logChunk) {
	defer close(ch)
	rc, err := docker.ServiceLogStream(ctx, id, logTailLines)
	if err != nil {
		select {
		case ch <- logChunk{err: err}:
		case <-ctx.Done():
		}
		return
	}
	defer rc.Close()
	pr, pw := io.Pipe()
	go func() {
		_, copyErr := stdcopy.StdCopy(pw, pw, rc)
		_ = pw.CloseWithError(copyErr)
	}()
	defer pr.Close()
	go func() {
		<-ctx.Done()
		pr.Close()
	}()
	scanner := bufio.NewScanner(pr)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	var batch []string
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	flush := func() {
		if len(batch) == 0 {
			return
		}
		out := batch
		batch = nil
		select {
		case ch <- logChunk{lines: out}:
		case <-ctx.Done():
		}
	}
	for scanner.Scan() {
		batch = append(batch, scanner.Text())
		if len(batch) >= 100 {
			flush()
		} else {
			select {
			case <-ticker.C:
				flush()
			default:
			}
		}
	}
	flush()
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		select {
		case ch <- logChunk{err: err}:
		case <-ctx.Done():
		}
	}
}

// Update handles stream messages and viewer keys.
func (v *LogViewer) Update(msg tea.Msg) tea.Cmd {
	if chunk, ok := msg.(logChunk); ok {
		if chunk.closed {
			v.done = true
			return nil
		}
		if chunk.err != nil {
			v.err = chunk.err
			v.done = true
			return nil
		}
		v.pushLines(chunk.lines)
		return waitLogChunk(v.ch)
	}
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	switch strings.ToLower(keyMsg.String()) {
	case "up", "k":
		v.scroll(1)
	case "down", "j":
		v.scroll(-1)
	case "pgup":
		v.scroll(max(v.height-1, 1))
	case "pgdown":
		v.scroll(-max(v.height-1, 1))
	case "home":
		v.scrollToTop()
	case "end":
		v.scrollToBottom()
	case "esc":
		v.Done = true
	}
	return nil
}

// pushLines appends lines, keeping the view stable unless following.
func (v *LogViewer) pushLines(batch []string) {
	v.lines = append(v.lines, batch...)
	if len(v.lines) > maxLogLines {
		v.lines = append([]string{}, v.lines[len(v.lines)-maxLogLines:]...)
	}
	if !v.follow {
		rows := 0
		for _, line := range batch {
			rows += len(wrapLine(line, v.wrapWidth()))
		}
		v.offset += rows
	}
	v.clampOffset()
}

// scroll moves the viewport up (positive) or down, pausing follow.
func (v *LogViewer) scroll(up int) {
	v.offset += up
	v.clampOffset()
	v.follow = v.offset == 0
}

// scrollToTop jumps to the oldest line.
func (v *LogViewer) scrollToTop() {
	v.offset = max(len(v.wrapped())-v.height, 0)
	v.follow = false
}

// scrollToBottom resumes following the tail.
func (v *LogViewer) scrollToBottom() {
	v.offset = 0
	v.follow = true
}

func (v *LogViewer) clampOffset() {
	if v.offset < 0 {
		v.offset = 0
	}
	if maxOff := len(v.wrapped()) - v.height; v.offset > maxOff {
		v.offset = max(maxOff, 0)
	}
}

// wrapWidth returns the effective wrap column.
func (v *LogViewer) wrapWidth() int {
	if v.width > 0 {
		return v.width
	}
	return 80
}

// wrapped returns all lines wrapped to the view width.
func (v *LogViewer) wrapped() []string {
	out := make([]string, 0, len(v.lines))
	for _, line := range v.lines {
		out = append(out, wrapLine(line, v.wrapWidth())...)
	}
	return out
}

// wrapLine wraps one log line to width runes, breaking at spaces when
// possible and hard-breaking words longer than the width.
func wrapLine(s string, width int) []string {
	if width < 1 {
		width = 1
	}
	runes := []rune(s)
	if len(runes) <= width {
		return []string{s}
	}
	var out []string
	start := 0
	for start < len(runes) {
		if len(runes)-start <= width {
			out = append(out, string(runes[start:]))
			break
		}
		end := start + width
		br := -1
		for i := end; i > start; i-- {
			if runes[i] == ' ' || runes[i] == '\t' {
				br = i
				break
			}
		}
		if br <= start {
			out = append(out, string(runes[start:end]))
			start = end
			continue
		}
		out = append(out, string(runes[start:br]))
		start = br + 1
		for start < len(runes) && (runes[start] == ' ' || runes[start] == '\t') {
			start++
		}
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

// visible returns the viewport rows (wrapped).
func (v *LogViewer) visible() []string {
	rows := v.wrapped()
	h := max(v.height, 1)
	end := len(rows) - v.offset
	if end < 0 {
		end = 0
	}
	if end > len(rows) {
		end = len(rows)
	}
	start := max(end-h, 0)
	return rows[start:end]
}

// View renders the viewer in a w*h area.
func (v *LogViewer) View(st theme.Styles, w, h int) string {
	v.height = max(h-2, 1)
	v.width = max(w-2, 1)
	var b strings.Builder
	title := "Logs of " + v.svcName + "  (" + itoa(uint64(len(v.lines))) + " lines)"
	b.WriteString(st.Accent.Render(title) + "\n\n")
	if v.err != nil {
		b.WriteString(st.Error.Render("logs: "+v.err.Error()) + "\n")
		return b.String()
	}
	if len(v.lines) == 0 && !v.done {
		b.WriteString(st.Muted.Render("waiting for logs…") + "\n")
		return b.String()
	}
	for _, line := range v.visible() {
		b.WriteString(line + "\n")
	}
	var status string
	switch {
	case v.done:
		status = "stream ended • ESC back"
	case v.follow:
		status = "FOLLOWING • ↑/↓ scroll • ESC back"
	default:
		status = "PAUSED • END follows • ESC back"
	}
	b.WriteString("\n" + st.Muted.Render(status))
	return b.String()
}
