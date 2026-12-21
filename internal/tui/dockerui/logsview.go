package dockerui

import (
	"bufio"
	"context"
	"io"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bmunoz-dev/devutils/internal/docker"
)

// This file holds the full-screen logs view of one container.

const (
	maxLogLines    = 5000    // oldest lines are dropped beyond this
	maxLogLineSize = 1 << 20 // longest single line the scanner accepts
	logBatchSize   = 256     // most lines delivered to Update per message
	logTail        = "500"   // history shown when the view opens
	logsEndText    = "— fin del log —"
)

// logsView is the state of the logs screen. The stream is read by a
// goroutine that feeds lines, through a channel, to readLogs commands.
type logsView struct {
	id, name string
	gen      uint64 // identifies this stream; see logLinesMsg
	ctx      context.Context
	cancel   context.CancelFunc
	reader   io.Closer // nil until the stream opens

	lines   []string // everything received, oldest first (capped)
	ended   bool     // the stream finished
	paused  bool     // do not follow new lines
	filter  string   // applied filter, case-insensitive; "" shows all
	editing bool     // the filter box has the keyboard
	input   textinput.Model
	vp      viewport.Model
}

// logsOpenedMsg reports the result of opening a log stream.
type logsOpenedMsg struct {
	gen    uint64
	reader io.ReadCloser
	src    *logSource
	err    error
}

// logSource is what the scanner goroutine produces: the lines, and, once
// lines is closed, the error that ended the stream (nil for a normal end).
type logSource struct {
	lines <-chan string
	err   <-chan error // buffered; written before lines is closed
}

// logLinesMsg delivers a batch of lines of the stream with generation gen.
// A batch of another generation (a stream that was closed) is ignored. done
// means the stream ended.
type logLinesMsg struct {
	gen   uint64
	lines []string
	done  bool
	err   error // why the stream ended, when it was not a normal end
	src   *logSource
}

// openLogs switches to the logs view and starts following the container.
func (p *Panel) openLogs(c docker.Container) tea.Cmd {
	p.logGen++
	ctx, cancel := context.WithCancel(p.ctx)
	in := textinput.New()
	in.Prompt = "/ "
	in.Placeholder = "texto a buscar"
	p.logs = &logsView{id: c.ID, name: c.Name, gen: p.logGen, ctx: ctx, cancel: cancel, input: in, vp: viewport.New()}
	p.resizeLogs()
	p.refreshLogs()

	gen, svc := p.logGen, p.deps.Svc
	return func() tea.Msg {
		rd, err := svc.Logs(ctx, c.ID, docker.LogOptions{Follow: true, Tail: logTail})
		if err != nil {
			return logsOpenedMsg{gen: gen, err: err}
		}
		lines, errc := make(chan string), make(chan error, 1)
		go scanLogs(ctx, rd, lines, errc)
		return logsOpenedMsg{gen: gen, reader: rd, src: &logSource{lines: lines, err: errc}}
	}
}

// scanLogs sends each line of r to out until r ends or ctx is cancelled,
// then closes out. A read error (a line over the buffer limit, a dropped
// connection) goes to errc first, unless it is only the cancellation that
// closeLogs causes. Closing r unblocks a pending Scan.
func scanLogs(ctx context.Context, r io.Reader, out chan<- string, errc chan<- error) {
	defer close(out)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), maxLogLineSize)
	for sc.Scan() {
		select {
		case out <- cleanLogLine(sc.Text()):
		case <-ctx.Done():
			return
		}
	}
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		errc <- err
	}
}

// readLogs waits for a line and collects whatever else is already queued,
// so a busy container does not cost one message per line.
func readLogs(ctx context.Context, gen uint64, src *logSource) tea.Cmd {
	return func() tea.Msg {
		var first string
		var ok bool
		select {
		case first, ok = <-src.lines:
		case <-ctx.Done():
			return logLinesMsg{gen: gen, done: true}
		}
		if !ok {
			return logLinesMsg{gen: gen, done: true, err: src.failure()}
		}
		batch := []string{first}
		for len(batch) < logBatchSize {
			select {
			case l, ok := <-src.lines:
				if !ok {
					return logLinesMsg{gen: gen, lines: batch, done: true, err: src.failure()}
				}
				batch = append(batch, l)
			default:
				return logLinesMsg{gen: gen, lines: batch, src: src}
			}
		}
		return logLinesMsg{gen: gen, lines: batch, src: src}
	}
}

// failure returns the error that ended the stream, if any. Call it only
// after lines is closed.
func (s *logSource) failure() error {
	select {
	case err := <-s.err:
		return err
	default:
		return nil
	}
}

// onLogsOpened attaches the opened stream to the view, or discards it when
// the user already left (or reopened) the view.
func (p *Panel) onLogsOpened(msg logsOpenedMsg) tea.Cmd {
	if p.logs == nil || p.logs.gen != msg.gen {
		if msg.reader != nil {
			_ = msg.reader.Close()
		}
		return nil
	}
	if msg.err != nil {
		p.closeLogs()
		p.status = status{text: capitalize(msg.err.Error()), err: true} // it names the container
		return nil
	}
	p.logs.reader = msg.reader
	return p.readLogs(msg.src)
}

// readLogs is the command that reads the next batch of the current stream.
func (p *Panel) readLogs(src *logSource) tea.Cmd {
	return readLogs(p.logs.ctx, p.logs.gen, src)
}

// onLogLines appends a batch to the view.
func (p *Panel) onLogLines(msg logLinesMsg) tea.Cmd {
	v := p.logs
	if v == nil || v.gen != msg.gen {
		return nil
	}
	v.lines = append(v.lines, msg.lines...)
	if over := len(v.lines) - maxLogLines; over > 0 {
		v.lines = append([]string(nil), v.lines[over:]...)
	}
	if msg.done {
		v.ended = true
		if msg.err != nil {
			p.status = status{text: "Se interrumpió la lectura de los logs: " + msg.err.Error(), err: true}
		}
	}
	p.refreshLogs()
	if msg.done {
		return nil
	}
	return p.readLogs(msg.src)
}

// closeLogs leaves the logs view: it cancels the stream and closes its reader.
func (p *Panel) closeLogs() {
	if v := p.logs; v != nil {
		v.cancel()
		if v.reader != nil {
			_ = v.reader.Close()
		}
	}
	p.logs = nil
}

// onLogsKey handles a key press while the logs view is open.
func (p *Panel) onLogsKey(k tea.KeyPressMsg) tea.Cmd {
	v := p.logs
	if v.editing {
		return p.onFilterKey(k)
	}
	switch {
	case key.Matches(k, p.keys.Back):
		p.closeLogs()
	case key.Matches(k, p.keys.LogsPause):
		v.paused = !v.paused
		p.refreshLogs()
	case key.Matches(k, p.keys.LogsFilter):
		v.editing = true
		v.input.SetValue(v.filter)
		p.resizeLogs()
		return v.input.Focus()
	case key.Matches(k, p.keys.LogsEnd):
		v.paused = false
		p.refreshLogs()
	case key.Matches(k, p.keys.Up):
		v.vp.ScrollUp(1)
		v.paused = true // scrolling away from the end stops following
	case key.Matches(k, p.keys.Down):
		v.vp.ScrollDown(1)
	case key.Matches(k, p.keys.PageUp):
		v.vp.PageUp()
		v.paused = true
	case key.Matches(k, p.keys.PageDown):
		v.vp.PageDown()
	}
	return nil
}

// onFilterKey handles the keys of the filter box: enter applies the text,
// esc clears the filter, anything else edits.
func (p *Panel) onFilterKey(k tea.KeyPressMsg) tea.Cmd {
	v := p.logs
	switch k.String() {
	case "enter":
		v.filter = strings.TrimSpace(v.input.Value())
	case "esc":
		v.filter = ""
	default:
		var cmd tea.Cmd
		v.input, cmd = v.input.Update(k)
		return cmd
	}
	v.editing = false
	v.input.Blur()
	p.resizeLogs()
	p.refreshLogs()
	return nil
}

// resizeLogs fits the viewport to the body: the screen minus the title, the
// info line, the rule, and the filter box while it is open.
func (p *Panel) resizeLogs() {
	v := p.logs
	h := p.bodyHeight()
	if v.editing {
		h--
	}
	v.vp.SetWidth(p.width)
	v.vp.SetHeight(max(h, 1))
	v.input.SetWidth(max(p.width-4, 1))
}

// refreshLogs rebuilds the visible text from the lines and the filter, and
// follows the end unless paused.
func (p *Panel) refreshLogs() {
	v := p.logs
	var out []string
	for _, l := range v.lines {
		if v.filter == "" || containsFold(l, v.filter) {
			out = append(out, p.highlight(l, v.filter))
		}
	}
	if v.ended {
		out = append(out, p.theme.Dim.Render(logsEndText))
	}
	v.vp.SetContentLines(out)
	if !v.paused {
		v.vp.GotoBottom()
	}
}

// containsFold reports whether s contains sub, ignoring case.
func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// highlight paints every case-insensitive occurrence of sub in line with the
// theme's accent. It leaves the line alone when lowercasing would shift the
// byte offsets (some non-ASCII letters change length).
func (p *Panel) highlight(line, sub string) string {
	lower, needle := strings.ToLower(line), strings.ToLower(sub)
	if sub == "" || len(lower) != len(line) {
		return line
	}
	var b strings.Builder
	for {
		i := strings.Index(lower, needle)
		if i < 0 {
			break
		}
		b.WriteString(line[:i])
		b.WriteString(p.theme.Accent.Reverse(true).Render(line[i : i+len(needle)]))
		line, lower = line[i+len(needle):], lower[i+len(needle):]
	}
	return b.String() + line
}

// logsBody renders the logs screen between the header and the status line:
// an info line, a rule, the viewport and, while editing, the filter box.
func (p *Panel) logsBody() []string {
	v, t := p.logs, p.theme
	info := t.Title.Render(v.name)
	if v.filter != "" {
		info += "  " + t.Muted.Render("filtro: ") + t.Accent.Render(v.filter)
	}
	if v.paused {
		info += "  " + t.Warn.Bold(true).Render("PAUSADO")
	}
	lines := []string{padRight(info, p.width), p.ruleLine()}
	lines = append(lines, strings.Split(v.vp.View(), "\n")...)
	if v.editing {
		lines = append(lines, v.input.View())
	}
	return lines
}

// tabWidth is the distance between tab stops when a log line is expanded.
const tabWidth = 8

// cleanLogLine makes a log line safe to draw inside the panel. A container
// writes whatever its program prints, and the terminal would obey it: a tab
// has no fixed width, "\x1b[2J" clears the screen, "\r" moves the cursor.
// So tabs become spaces up to the next tab stop, colors (SGR sequences,
// "\x1b[…m") are kept, and every other control character or escape
// sequence is dropped.
func cleanLogLine(s string) string {
	var b strings.Builder
	col := 0 // visible column of the output so far, for the tab stops
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == '\t':
			n := tabWidth - col%tabWidth
			b.WriteString(strings.Repeat(" ", n))
			col += n
			i++
		case c == 0x1b: // ESC starts an escape sequence
			end, isSGR := escapeEnd(s, i)
			if isSGR {
				b.WriteString(s[i:end])
			}
			i = end
		case c < 0x20 || c == 0x7f: // other C0 controls: bell, CR, backspace…
			i++
		default:
			r, size := utf8.DecodeRuneInString(s[i:])
			if r < 0x80 || r > 0x9f { // U+0080–U+009F are the C1 controls
				b.WriteString(s[i : i+size])
				col += ansi.StringWidth(s[i : i+size])
			}
			i += size
		}
	}
	return b.String()
}

// escapeEnd returns where the escape sequence that starts at s[i] (an ESC)
// ends, and whether it is an SGR (color/style) sequence. The forms are
// those of ECMA-48: CSI ("ESC [" parameters, final byte), string
// sequences such as OSC ("ESC ]" … up to BEL or "ESC \"), and two-byte
// escapes. An unfinished sequence runs to the end of the line.
func escapeEnd(s string, i int) (end int, isSGR bool) {
	if i+1 >= len(s) {
		return len(s), false
	}
	switch s[i+1] {
	case '[': // CSI: parameter and intermediate bytes, then one final byte
		j := i + 2
		for j < len(s) && s[j] >= 0x20 && s[j] <= 0x3f {
			j++
		}
		if j < len(s) && s[j] >= 0x40 && s[j] <= 0x7e {
			return j + 1, s[j] == 'm'
		}
		return j, false
	case ']', 'P', '_', '^', 'X': // OSC, DCS, APC, PM, SOS: strings
		for j := i + 2; j < len(s); j++ {
			if s[j] == 0x07 {
				return j + 1, false
			}
			if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
				return j + 2, false
			}
		}
		return len(s), false
	default: // ESC plus one character
		return i + 2, false
	}
}
