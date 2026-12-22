package dockerui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bmunoz-dev/devutils/internal/docker"
)

// fullWindow returns a minute of samples of a busy container.
func fullWindow() []docker.StatsSample {
	t0 := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	out := make([]docker.StatsSample, statsWindow)
	var rx, tx, rd, wr uint64
	for i := range out {
		rx += uint64(i%7) * 1024
		tx += uint64(i%3) * 512
		rd += uint64(i%5) * 4096
		wr += uint64(i%4) * 2048
		out[i] = docker.StatsSample{
			At: t0.Add(time.Duration(i) * time.Second), CPUPercent: float64(i % 20), CPUAvailable: true,
			MemUsage: 210 << 20, MemLimit: 512 << 20, MemAvailable: true,
			NetRxBytes: rx, NetTxBytes: tx, BlkReadBytes: rd, BlkWriteBytes: wr, BlkAvailable: true,
		}
	}
	return out
}

func hasBraille(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r > 0x2800 && r <= 0x28FF })
}

// from returns the lines starting at the first one with text.
func from(lines []string, text string) []string {
	for i, l := range lines {
		if strings.Contains(l, text) {
			return lines[i:]
		}
	}
	return nil
}

// layoutSizes has one size of the metrics area for each layout.
var layoutSizes = [][2]int{{70, 20}, {70, 12}, {46, 13}, {34, 13}}

func TestMetricLines_Layouts(t *testing.T) {
	p := newTestPanel(t, fixture())
	metrics := func(w, h int) []string { return p.metricLines(fullWindow(), w, h) }

	wide := metrics(70, 20)
	all := strings.Join(wide, "\n")
	for _, want := range []string{"MEMORIA", "-60s", "ahora", "41%", "210MiB / 512MiB"} {
		if !strings.Contains(all, want) {
			t.Errorf("wide layout lacks %q:\n%s", want, all)
		}
	}
	if strings.Contains(all, "…") {
		t.Errorf("nothing should be cut in the wide layout:\n%s", all)
	}
	if red := from(wide, "RED"); len(red) < 4 || !hasBraille(strings.Join(red[1:4], "")) {
		t.Errorf("wide layout should chart the network:\n%s", all)
	}

	short := metrics(70, 12)
	if !strings.Contains(strings.Join(short, "\n"), "MEMORIA") {
		t.Errorf("ring missing: %q", short)
	}
	if red := from(short, "RED"); red == nil || hasBraille(strings.Join(red, "")) {
		t.Errorf("without height the network is only figures: %q", red)
	}

	medium := metrics(46, 13)
	if !hasBraille(strings.Join(medium, "")) {
		t.Errorf("medium layout should chart the CPU: %q", medium)
	}
	if mem := from(medium, "MEM"); mem == nil || !strings.Contains(mem[0], "█") {
		t.Errorf("medium layout should have a memory bar: %q", medium)
	}

	compact := metrics(34, 13)
	if len(compact) != 4 || hasBraille(strings.Join(compact, "")) {
		t.Errorf("compact layout is one line per metric: %q", compact)
	}
}

func TestMetricLines_Fits(t *testing.T) {
	p := newTestPanel(t, fixture())
	samples := fullWindow()
	for w := 1; w <= 120; w++ {
		for h := 4; h <= 40; h++ {
			lines := p.metricLines(samples, w, h)
			if len(lines) > h {
				t.Fatalf("%dx%d: %d lines", w, h, len(lines))
			}
			for _, l := range lines {
				if ansi.StringWidth(l) > w {
					t.Fatalf("%dx%d: line too wide: %q", w, h, l)
				}
			}
		}
	}
}

func TestMetricLines_NoMemoryLimit(t *testing.T) {
	p := newTestPanel(t, fixture())
	samples := fullWindow()
	for i := range samples {
		samples[i].MemLimit = 0
		samples[i].CPUAvailable = false // so the only possible chart is memory
	}
	for _, size := range layoutSizes {
		lines := p.metricLines(samples, size[0], size[1])
		end := len(lines) - len(from(lines, "RED"))
		mem := strings.ReplaceAll(strings.Join(lines[:end], "\n"), "n/d", "") // the CPU's
		if !strings.Contains(mem, "210MiB") || strings.ContainsAny(mem, "%/█░") || hasBraille(mem) {
			t.Errorf("%v: memory without a limit: %q", size, mem)
		}
	}
}

func TestMetricLines_FirstSample(t *testing.T) {
	p := newTestPanel(t, fixture())
	for _, size := range layoutSizes {
		lines := from(p.metricLines(fullWindow()[:1], size[0], size[1]), "RED")
		text := strings.Join(lines, "\n")
		if strings.Count(text, "…") != 2 || strings.Contains(text, "B/s") {
			t.Errorf("%v: rates need two samples: %q", size, text)
		}
	}
}

func TestMetricLines_CounterReset(t *testing.T) {
	p := newTestPanel(t, fixture())
	samples := fullWindow()
	samples[len(samples)-1].NetRxBytes = 0
	for _, size := range layoutSizes {
		if red := from(p.metricLines(samples, size[0], size[1]), "RED"); !strings.Contains(red[0], "↓ 0B/s") {
			t.Errorf("%v: a counter that goes back is not traffic: %q", size, red[0])
		}
	}
}

func TestMetricLines_NotAvailable(t *testing.T) {
	p := newTestPanel(t, fixture())
	samples := fullWindow()
	for i := range samples {
		samples[i].CPUAvailable, samples[i].MemAvailable, samples[i].BlkAvailable = false, false, false
	}
	for _, size := range layoutSizes {
		lines := p.metricLines(samples, size[0], size[1])
		text := strings.Join(lines, "\n")
		if strings.Count(text, "n/d") != 3 {
			t.Errorf("%v: want n/d for CPU, memory and disk:\n%s", size, text)
		}
		noNet := strings.Join(append(lines[:len(lines)-len(from(lines, "RED"))], from(lines, "DISCO")...), "")
		if hasBraille(noNet) || strings.ContainsAny(noNet, "█░") {
			t.Errorf("%v: nothing to chart:\n%s", size, text)
		}
	}
}

func TestPanel_PortsAlwaysVisible(t *testing.T) {
	for _, width := range []int{120, 80, 60} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			fake := fixture()
			fake.Stats = map[string][]docker.StatsSample{"api1": fullWindow()}
			p := newTestPanel(t, fake)
			drain(t, p, p.Init())
			p.Update(tea.WindowSizeMsg{Width: width, Height: 24})
			press(t, p, "down")
			if v := view(p); !strings.Contains(v, "Puertos") || !strings.Contains(v, "Imagen") {
				t.Errorf("ports and image should be visible:\n%s", v)
			}
		})
	}
}

// Without a limit of its own a container reports the RAM of the host, so tiny
// shares are common. "0%" would say it uses nothing.
func TestMetricLines_SmallMemoryShare(t *testing.T) {
	p := newTestPanel(t, fixture())
	samples := fullWindow()
	for i := range samples {
		samples[i].MemUsage, samples[i].MemLimit = 30<<20, 16<<30
	}
	for _, size := range layoutSizes {
		text := strings.Join(p.metricLines(samples, size[0], size[1]), "\n")
		if !strings.Contains(text, "<1%") {
			t.Errorf("%v: want <1%%:\n%s", size, text)
		}
	}
}

// A few bytes in an idle container must not look like a heavy transfer.
func TestMetricLines_IdleNetworkStaysLow(t *testing.T) {
	p := newTestPanel(t, fixture())
	samples := fullWindow()
	for i := range samples {
		samples[i].NetTxBytes, samples[i].NetRxBytes = 0, 0
		if i >= 30 {
			samples[i].NetRxBytes = 66
		}
	}
	red := from(p.metricLines(samples, 70, 20), "RED")
	if hasBraille(red[1]) || hasBraille(red[2]) {
		t.Errorf("66 bytes fill the chart:\n%s", strings.Join(red[:4], "\n"))
	}
}

func TestMetricLines_RateScale(t *testing.T) {
	p := newTestPanel(t, fixture())
	// fullWindow peaks at 6 KiB/s of network and 16 KiB/s of disk.
	lines := p.metricLines(fullWindow(), 70, 20)
	for name, top := range map[string]string{"RED": "10KiB│", "DISCO": "20KiB│"} {
		chart := from(lines, name)
		if !strings.Contains(chart[1], top) || !strings.Contains(chart[3], " 0│") {
			t.Errorf("%s should show its scale, from 0 to %s:\n%s", name, top, strings.Join(chart[:4], "\n"))
		}
	}
}

func TestRateTop(t *testing.T) {
	const kib, mib = 1024.0, 1024.0 * 1024
	for v, want := range map[float64]float64{
		0: kib, 66: kib, 3 * kib: 5 * kib, 300 * kib: 500 * kib,
		700 * kib: mib, 1010 * kib: mib, mib: mib, 4.9 * mib: 5 * mib,
	} {
		if got := rateTop(v); got != want {
			t.Errorf("rateTop(%v) = %v, want %v", v, got, want)
		}
	}
}

// In a very short terminal the blank lines go first, then the metrics.
func TestPanel_ShortTerminalKeepsPorts(t *testing.T) {
	fake := fixture()
	fake.Stats = map[string][]docker.StatsSample{"api1": fullWindow()}
	p := newTestPanel(t, fake)
	drain(t, p, p.Init())
	press(t, p, "down")
	for _, width := range []int{120, 80, 60} {
		for height := 9; height <= 24; height++ {
			p.Update(tea.WindowSizeMsg{Width: width, Height: height})
			v := view(p)
			if !strings.Contains(v, "Puertos") || !strings.Contains(v, "Imagen") {
				t.Errorf("%dx%d: ports and image should be visible:\n%s", width, height, v)
			}
			if n := strings.Count(v, "\n") + 1; n > height {
				t.Errorf("%dx%d: %d lines", width, height, n)
			}
		}
	}
}
