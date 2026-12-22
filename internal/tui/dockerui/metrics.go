package dockerui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/output"
	"github.com/bmunoz-dev/devutils/internal/tui"
	"github.com/bmunoz-dev/devutils/internal/tui/components"
)

// This file draws the live metrics of the selected container. Each metric has
// the chart that answers its question: the CPU is an area (when were the
// peaks?), the memory a gauge (how much is left?), and network and disk are
// pairs of lines (which way does the traffic go?).

// Sizes of the pieces of the layouts, in cells.
const (
	ringW, ringH = 14, 7
	memColumnW   = 20 // fits "1.234GiB / 15.52GiB"
	cpuPlotH     = 6  // makes the CPU column as tall as the memory one
	labelW       = 6  // "DISCO "
	minCPUTop    = 5  // lowest top of the CPU scale, in %

	// Lowest top of the network and disk scales, in bytes per second, so a few
	// bytes in an idle container do not look like a heavy transfer.
	minRateTop = 1024
)

// metricLines draws the metrics in at most width x height cells, with the
// richest layout that fits. samples is non-empty. A metric that does not
// exist shows "n/d"; rates need two samples and show "…" until then.
func (p *Panel) metricLines(samples []docker.StatsSample, width, height int) []string {
	m := newMetrics(samples, width, p.theme)
	var lines []string
	switch {
	case width >= 60 && height >= 11:
		lines = m.wide(height)
	case width >= 42 && height >= 8:
		lines = m.medium(height)
	default:
		lines = m.compact()
	}
	lines = lines[:min(len(lines), max(height, 0))]
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, width, "…")
	}
	return lines
}

// metrics is what the layouts draw, already computed from the samples.
type metrics struct {
	theme tui.Theme
	width int
	last  docker.StatsSample
	cpu   []float64      // one per sample
	rates []docker.Rates // one per pair of consecutive samples
}

func newMetrics(samples []docker.StatsSample, width int, theme tui.Theme) metrics {
	m := metrics{theme: theme, width: width, last: samples[len(samples)-1]}
	for i, s := range samples {
		m.cpu = append(m.cpu, s.CPUPercent)
		if i > 0 {
			m.rates = append(m.rates, docker.RatesBetween(samples[i-1], s))
		}
	}
	return m
}

// ---- layouts ----

// wide puts the CPU beside the memory gauge and, if the height allows it,
// charts for network and disk below.
func (m metrics) wide(height int) []string {
	const gap = 2
	cpuW := m.width - memColumnW - gap
	cpu, mem := m.cpuChart(cpuW, cpuPlotH), m.memGauge()
	var lines []string
	for i := range max(len(cpu), len(mem)) {
		left, right := "", ""
		if i < len(cpu) {
			left = cpu[i]
		}
		if i < len(mem) {
			right = mem[i]
		}
		lines = append(lines, padRight(left, cpuW+gap)+right)
	}

	const top = cpuPlotH + 3 // the block above: title, plot, axis and times
	spare := height - top - 2*(1+3)
	if spare < 0 { // no room for two titles with three rows of chart each
		if height >= top+3 {
			lines = append(lines, "")
		}
		return append(lines, m.netLine(), m.diskLine())
	}
	// Spare lines become first the blank lines between blocks, then taller
	// charts, up to a point: these two are secondary.
	plotH := 3 + min(max(spare-2, 0)/2, 3)
	if spare >= 1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.ratesChart("RED", "↓", "↑", m.netRates, plotH)...)
	if spare >= 2 {
		lines = append(lines, "")
	}
	if !m.last.BlkAvailable {
		return append(lines, m.diskLine())
	}
	return append(lines, m.ratesChart("DISCO", "r", "w", m.diskRates, plotH)...)
}

// medium charts only the CPU; the rest is one line each.
func (m metrics) medium(height int) []string {
	const others = 6 // CPU title, axis and times; memory, network and disk
	plotH := min(max(height-others-1, 2), 8)
	lines := m.cpuChart(m.width, plotH)
	if plotH+others < height {
		lines = append(lines, "")
	}
	return append(lines, m.memLine(), m.netLine(), m.diskLine())
}

// compact is one line per metric.
func (m metrics) compact() []string {
	cpu := m.label("CPU") + output.NA
	if m.last.CPUAvailable {
		value := output.Percent(m.last.CPUPercent)
		spark := ""
		if w := min(m.width-labelW-len(value)-1, statsWindow); w >= 4 {
			spark = components.Sparkline(m.cpu, w, m.cpuTop()) + " "
		}
		cpu = m.label("CPU") + spark + value
	}
	return []string{cpu, m.memLine(), m.netLine(), m.diskLine()}
}

// ---- pieces ----

func (m metrics) label(s string) string {
	return m.theme.Title.Render(fmt.Sprintf("%-*s", labelW, s))
}

// heading is "NAME ───── value", width cells wide. The value may be empty.
func (m metrics) heading(name, value string, width int) string {
	if value != "" {
		value = " " + value
	}
	rule := max(width-ansi.StringWidth(name)-1-ansi.StringWidth(value), 1)
	return m.theme.Title.Render(name) + " " + m.theme.Border.Render(strings.Repeat("─", rule)) + value
}

// cpuTop is the top of the CPU scale. It follows the recent usage, so a
// container at 2 % is not a flat line, and goes over 100 % with several cores.
func (m metrics) cpuTop() float64 {
	top := 0.0
	for _, v := range m.cpu {
		top = max(top, v)
	}
	return components.NiceTop(top, minCPUTop)
}

// cpuChart is the area chart with its scale: plotH rows plus the title, the
// axis and the times. Without the metric it is just one line.
func (m metrics) cpuChart(width, plotH int) []string {
	t := m.theme
	if !m.last.CPUAvailable {
		return []string{m.heading("CPU", output.NA, width)}
	}
	top := m.cpuTop()
	number := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	scaleW := max(len(number(top)), len(number(top/2)))
	scale := func(text, edge string) string {
		return t.Muted.Render(fmt.Sprintf("%*s", scaleW, text)) + t.Border.Render(edge)
	}

	plotW := width - scaleW - 1
	lines := []string{m.heading("CPU", output.Percent(m.last.CPUPercent), width)}
	for i, row := range components.Area(m.cpu, statsWindow, plotW, plotH, top) {
		text := ""
		switch i {
		case 0:
			text = number(top)
		case plotH / 2:
			text = number(top / 2)
		}
		lines = append(lines, scale(text, "│")+row)
	}
	start, end := fmt.Sprintf("-%ds", statsWindow), "ahora"
	return append(lines,
		scale("0", "└"+strings.Repeat("─", plotW)),
		strings.Repeat(" ", scaleW+1)+
			t.Muted.Render(start+strings.Repeat(" ", max(plotW-len(start)-len(end), 1))+end),
	)
}

// memShare is the part of the limit in use. ok is false when there is no
// limit to compare with.
func (m metrics) memShare() (share float64, ok bool) {
	if !m.last.MemAvailable || m.last.MemLimit == 0 {
		return 0, false
	}
	return float64(m.last.MemUsage) / float64(m.last.MemLimit), true
}

// shareText is a share as a percentage. A small one is "<1%", never "0%".
func shareText(share float64) string {
	if share > 0 && share < 0.01 {
		return "<1%"
	}
	return fmt.Sprintf("%.0f%%", share*100)
}

// memText is "used / limit", or whatever is known of it.
func (m metrics) memText() string {
	switch {
	case !m.last.MemAvailable:
		return output.NA
	case m.last.MemLimit == 0:
		return output.Bytes(m.last.MemUsage)
	}
	return output.Bytes(m.last.MemUsage) + " / " + output.Bytes(m.last.MemLimit)
}

// memGauge is the memory column of the wide layout.
func (m metrics) memGauge() []string {
	centred := func(s string) string {
		return strings.Repeat(" ", max(memColumnW-ansi.StringWidth(s), 0)/2) + s
	}
	lines := []string{m.heading("MEMORIA", "", memColumnW)}
	if share, ok := m.memShare(); ok {
		for _, row := range components.Ring(share, ringW, ringH, shareText(share)) {
			lines = append(lines, centred(row))
		}
	}
	return append(lines, centred(m.memText()))
}

// memLine is the memory in one line: a bar, the share and, if they fit, the
// amounts.
func (m metrics) memLine() string {
	const minBar, maxBar = 4, 30
	share, ok := m.memShare()
	if !ok {
		return m.label("MEM") + m.memText()
	}
	text := shareText(share)
	room := m.width - labelW - 1
	if long := text + "  " + m.memText(); room-ansi.StringWidth(long) >= minBar {
		text = long
	}
	bar := ""
	if w := min(room-ansi.StringWidth(text), maxBar); w >= minBar {
		bar = components.Bar(share, w) + " "
	}
	return m.label("MEM") + bar + text
}

func (m metrics) netRates(r docker.Rates) (in, out float64)  { return r.NetRx, r.NetTx }
func (m metrics) diskRates(r docker.Rates) (in, out float64) { return r.BlkRead, r.BlkWrite }

func (m metrics) netLine() string {
	if len(m.rates) == 0 {
		return m.label("RED") + "…"
	}
	in, out := m.netRates(m.rates[len(m.rates)-1])
	return m.label("RED") + "↓ " + output.Rate(in) + "  ↑ " + output.Rate(out)
}

func (m metrics) diskLine() string {
	switch {
	case !m.last.BlkAvailable:
		return m.label("DISCO") + output.NA
	case len(m.rates) == 0:
		return m.label("DISCO") + "…"
	}
	in, out := m.diskRates(m.rates[len(m.rates)-1])
	return m.label("DISCO") + "r " + output.Rate(in) + "  w " + output.Rate(out)
}

// rateTop is the top of the scale for a largest rate of v bytes per second:
// 1, 2, 5, 10… 500 of the unit that suits it. NiceTop alone would count in
// thousands, and its round numbers would read as "4.768MiB".
func rateTop(v float64) float64 {
	unit := 1024.0
	for v > unit*1024 {
		unit *= 1024
	}
	top := components.NiceTop(v/unit, 1)
	if top > 500 {
		top = 1024 // one of the next unit
	}
	return max(top*unit, minRateTop)
}

// ratesChart draws the two directions of a metric on one scale. The title is
// also the legend: it shows the stroke of each one.
func (m metrics) ratesChart(name, inMark, outMark string, pick func(docker.Rates) (in, out float64), plotH int) []string {
	if len(m.rates) == 0 {
		return []string{m.heading(name, "…", m.width)}
	}
	var ins, outs []float64
	highest := 0.0
	for _, r := range m.rates {
		in, out := pick(r)
		ins, outs = append(ins, in), append(outs, out)
		highest = max(highest, in, out)
	}
	last := len(ins) - 1
	value := "━ " + inMark + " " + output.Rate(ins[last]) + "   ┄ " + outMark + " " + output.Rate(outs[last])
	lines := []string{m.heading(name, value, m.width)}

	const scaleW = 6 // fits "500KiB", so both charts start at the same column
	top := rateTop(highest)
	// There is one rate less than samples.
	for i, row := range components.Lines(ins, outs, statsWindow-1, m.width-scaleW-1, plotH, top) {
		text := ""
		switch i {
		case 0:
			text = output.Bytes(uint64(top))
		case plotH - 1:
			text = "0"
		}
		lines = append(lines, m.theme.Muted.Render(fmt.Sprintf("%*s", scaleW, text))+m.theme.Border.Render("│")+row)
	}
	return lines
}
