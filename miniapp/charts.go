package miniapp

import (
	"cmp"
	"fmt"
	"math"
	"strings"

	"github.com/xleotranx/hako/openui"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
	"github.com/xleotranx/wada-kit/native"
)

const (
	plotHeight = 180
	maxPoints  = 400
	maxSeries  = 5  // each with a color of its own
	barWidth   = 24 // at most
)

type series struct {
	name   string
	values []float64 // NaN where there is none
	color  ui.Color
}

// ink is the color of the i-th set of data. The order was checked to stay
// distinct for color-blind readers, on the cards of both themes: the dark one
// takes the middle between the light theme's colors, too dark there, and its
// own, too pale.
func (v *view) ink(i int) ui.Color {
	inks := func(p native.Palette) []ui.Color {
		return []ui.Color{p.Orange, p.Projects[0].Mark, p.GreenBadge, p.Projects[1].Mark, p.Projects[3].Mark}
	}
	if i >= maxSeries {
		return v.pal.Muted
	}
	color := inks(native.PaletteOf(native.LightTheme()))[i]
	if v.t.Dark {
		return color.Mix(inks(native.PaletteOf(native.DarkTheme()))[i], .5)
	}
	return color
}

// chartData reads the labels and the sets of values of a chart.
func (v *view) chartData(el *openui.Element) (labels []string, sets []series) {
	read := func(vals []any) []float64 {
		var out []float64
		for _, x := range vals[:min(len(vals), maxPoints)] {
			n := openui.ToNumber(x)
			if _, ok := x.(*openui.Element); ok || x == nil || math.IsInf(n, 0) {
				n = math.NaN()
			}
			out = append(out, n)
		}
		return out
	}
	if several := elements(el.Props["values"], "Series"); len(several) > 0 {
		for i, s := range several[:min(len(several), maxSeries)] {
			sets = append(sets, series{str(s, "name"), read(values(s.Props["values"])), v.ink(i)})
		}
	} else {
		sets = []series{{"", read(values(el.Props["values"])), v.ink(0)}}
	}
	for _, x := range values(el.Props["labels"]) {
		label := openui.ToText(x)
		if d, ok := parseDate(x); ok {
			label = d.Format("Jan 2")
		}
		labels = append(labels, label)
	}
	n := min(len(labels), maxPoints)
	if n == 0 {
		for _, s := range sets {
			n = max(n, len(s.values))
		}
		labels = make([]string, n)
	}
	for i := range sets {
		for len(sets[i].values) < n {
			sets[i].values = append(sets[i].values, math.NaN())
		}
		sets[i].values = sets[i].values[:n]
	}
	return labels[:n], sets
}

// short writes a number of an axis.
func short(n float64) string {
	for _, u := range []struct {
		size float64
		name string
	}{{1e9, "B"}, {1e6, "M"}, {1e4, "K"}} {
		if math.Abs(n) >= u.size {
			if u.name == "K" {
				u.size = 1e3
			}
			return grouped(n/u.size, 1, false) + u.name
		}
	}
	return grouped(n, 2, false)
}

func shown(n float64) string {
	if math.IsNaN(n) {
		return "–"
	}
	return grouped(n, 2, false)
}

// frame draws the card of a chart: its title, what build makes, and the names
// of its sets of data.
func (v *view) frame(c *ui.Context, el *openui.Element, sets []series, some bool, build func(width float32)) {
	var box ui.Element
	sides := float32(42) // the numbers on the left
	if v.inCard {
		box = ui.Column(c).FillWidth().Gap(10)
	} else {
		box = v.box(c)
		sides += 28
	}
	width := box.Bounds().W - sides // of the last frame
	if width <= 0 {
		width = 420
	}
	box.Children(func() {
		v.heading(c, str(el, "title"), "")
		if !some {
			v.nothing(c, "No data yet", "")
			return
		}
		build(width)
		if len(sets) < 2 {
			return
		}
		ui.Row(c).FillWidth().Wrap().GapX(14).GapY(4).Children(func() {
			for _, s := range sets {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Width(8).Height(8).Radius(2).Background(s.color)
					ui.Text(c, s.name).FontSize(12).TextColor(v.pal.Muted)
				})
			}
		})
	})
}

// labelWidth is about how wide the longest label is.
func labelWidth(labels []string) float32 {
	n := 0
	for _, l := range labels {
		n = max(n, ui.UTF16Len(l))
	}
	return float32(n)*6.2 + 10
}

// thin leaves out the ticks that there is no room for.
func thin(ticks []chart.Tick, labels []string, width float32) []chart.Tick {
	step := int(math.Ceil(float64(float32(len(labels)) * labelWidth(labels) / width)))
	var out []chart.Tick
	for i := 0; i < len(ticks); i += max(step, 1) {
		out = append(out, ticks[i])
	}
	return out
}

func describe(el *openui.Element, labels []string, sets []series) string {
	var parts []string
	for i, l := range labels[:min(len(labels), 30)] {
		for _, s := range sets {
			parts = append(parts, strings.TrimSpace(l+" "+s.name)+": "+shown(s.values[i]))
		}
	}
	return strings.Join(parts, ", ")
}

// plot draws a plot with a scale of numbers up its left side.
func (v *view) plot(c *ui.Context, el *openui.Element, kind string, labels []string, sets []series, y chart.Linear, bottom []chart.Tick, build func(area ui.Element)) {
	y.Format = short
	ticks := y.Ticks(4)
	chart.Plot(c, chart.Axes{Left: ticks, Bottom: bottom, Label: func(_ chart.Side, t chart.Tick) {
		ui.Text(c, t.Label).FontSize(11.5).TextColor(v.pal.Muted).NoWrap()
	}}, func(area ui.Element) {
		area.Draw(func(p *ui.Painter, r ui.Rect) {
			for _, t := range ticks {
				p.Line(r.X, chart.Y(r, t.At), r.X+r.W, chart.Y(r, t.At), 1, v.pal.Hairline.Alpha(.7))
			}
		})
		build(area)
	}).FillWidth().Height(plotHeight).Gap(8).Label(cmp.Or(str(el, "title"), kind)).Description(describe(el, labels, sets))
}

func (v *view) barChart(c *ui.Context, el *openui.Element) {
	labels, sets := v.chartData(el)
	stacked := openui.Truthy(el.Props["stacked"]) && len(sets) > 1
	raw := make([][]float64, len(sets))
	lo, hi := 0.0, 0.0
	for i, s := range sets {
		raw[i] = s.values
		l, h := chart.Extent(s.values...)
		lo, hi = min(lo, l), max(hi, h)
	}
	bars := len(sets)
	stack := chart.Stack(raw, chart.StackStandard)
	if stacked {
		bars = 1
		for _, s := range stack {
			for _, seg := range s {
				lo, hi = min(lo, seg.Lo, seg.Hi), max(hi, seg.Lo, seg.Hi)
			}
		}
	}
	v.frame(c, el, sets, len(labels) > 0, func(width float32) {
		// Names that don't fit under their bars go beside them.
		if len(sets) == 1 && len(labels) <= 12 && lo == 0 && float32(len(labels))*labelWidth(labels) > width {
			v.rowBars(c, labels, sets[0], hi)
			return
		}
		written := len(sets) == 1 && len(labels) <= 8 // each bar has its number over it
		if written {
			hi *= 1.08
		}
		x, y := chart.NewBand(labels...).Padding(.35, .2), chart.NewLinear(lo, cmp.Or(hi-lo, 1)+lo).Nice(4)
		v.plot(c, el, "Bar chart", labels, sets, y, thin(x.Ticks(), labels, width), func(ui.Element) {
			for i, label := range labels {
				// Bars are no wider than barWidth, and 2 apart.
				slot := min((x.Band(i).Hi-x.Band(i).Lo)/float32(bars), (barWidth+2)/width)
				first := x.At(i) - slot*float32(bars)/2
				for s, set := range sets {
					n, from, to := set.values[i], 0.0, set.values[i]
					if math.IsNaN(n) {
						continue
					}
					at := chart.Span{Lo: first + 1/width, Hi: first + slot - 1/width}
					if stacked {
						from, to = stack[s][i].Lo, stack[s][i].Hi
					} else {
						at.Lo += slot * float32(s)
						at.Hi += slot * float32(s)
					}
					up := y.Span(min(from, to), max(from, to))
					if stacked && s > 0 {
						up.Lo = min(up.Lo+2.0/plotHeight, up.Hi)
					}
					tip := strings.TrimSpace(label+" "+set.name) + ": " + shown(n)
					bar := chart.Rect(c.Key([2]int{i, s}), at, up).Background(set.color).Tooltip(tip)
					if n >= 0 && (!stacked || s == len(sets)-1) {
						bar.Radius(4, 4, 0, 0)
					} else if !stacked {
						bar.Radius(0, 0, 4, 4)
					}
					if written && n >= 0 {
						chart.Anchor(c.Key([2]int{i, -1}), x.At(i), y.At(n), ui.Center, ui.End, func() {
							ui.Text(c, short(n)).FontSize(11.5).NoWrap().Margin(0, 0, 3, 0)
						})
					}
				}
			}
		})
	})
}

// rowBars draws bars along rows, for long names.
func (v *view) rowBars(c *ui.Context, labels []string, s series, hi float64) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		for i, label := range labels {
			share := 0.0
			if hi > 0 && s.values[i] > 0 {
				share = s.values[i] / hi
			}
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, label).FontSize(12.5).TextColor(v.pal.Muted).WidthPercent(34).SingleLine()
				ui.Row(c).Width(0).Grow(1).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Box(c).WidthPercent(float32(share)*82).MinWidth(2).Height(14).Radius(0, 4, 4, 0).Background(s.color)
					ui.Text(c, shown(s.values[i])).FontSize(12).NoWrap()
				})
			})
		}
	})
}

func (v *view) lineChart(c *ui.Context, el *openui.Element) {
	labels, sets := v.chartData(el)
	area := openui.Truthy(el.Props["area"])
	lo, hi, some := math.Inf(1), math.Inf(-1), false
	for _, s := range sets {
		for _, n := range s.values {
			if !math.IsNaN(n) {
				lo, hi, some = min(lo, n), max(hi, n), true
			}
		}
	}
	// Values far from zero show their change only on a scale of their own,
	// which an area would be wrong on: it is read from zero.
	if lo > 0 && lo < hi/2 {
		lo = 0
	}
	area = area && lo <= 0
	if lo == hi {
		lo, hi = lo-1, hi+1
	}
	v.frame(c, el, sets, some, func(width float32) {
		y := chart.NewLinear(lo, hi).Nice(4)
		xs, ticks := make([]float32, len(labels)), make([]chart.Tick, len(labels))
		side := min(labelWidth(labels)/2/width, .2) // room for half of the first and last label
		for i, l := range labels {
			xs[i] = .5
			if len(labels) > 1 {
				xs[i] = side + (1-2*side)*float32(i)/float32(len(labels)-1)
			}
			ticks[i] = chart.Tick{At: xs[i], Label: l}
		}
		v.plot(c, el, "Line chart", labels, sets, y, thin(ticks, labels, width), func(plot ui.Element) {
			lines := make([][]float32, len(sets))
			for s, set := range sets {
				for _, n := range set.values {
					at := float32(math.NaN())
					if !math.IsNaN(n) {
						at = y.At(n)
					}
					lines[s] = append(lines[s], at)
				}
			}
			chosen := ui.Local(plot, "point", func() int { return -1 })
			chart.Select(c, plot, chosen, xs, func(i int) string { return pointText(labels[i], sets, i, ", ") })
			ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Draw(func(p *ui.Painter, r ui.Rect) {
				for s, ys := range lines {
					if area && len(sets) == 1 { // several would blur together
						p.FillPath(chart.Area(r, xs, nil, ys, chart.CurveMonotone), sets[s].color.Alpha(.1))
					}
					p.StrokePath(chart.Line(r, xs, ys, chart.CurveMonotone), 2, sets[s].color)
				}
			})
			if len(labels) == 1 {
				*chosen = 0
			}
			i := *chosen
			if i < 0 || i >= len(labels) {
				return
			}
			chart.RuleX(c, xs[i], 1).Background(v.pal.Hairline)
			for s, ys := range lines {
				if !math.IsNaN(float64(ys[i])) {
					chart.Point(c, xs[i], ys[i], 12, 12).Radius(6).Background(sets[s].color).Border(2, v.pal.DetailBg)
				}
			}
			side := ui.Start
			if xs[i] > .5 {
				side = ui.End
			}
			chart.Anchor(c, xs[i], 1, side, ui.Start, func() {
				ui.Column(c).Margin(0, 8).Padding(5, 9).Radius(6).Background(v.pal.Raised).Border(1, v.pal.Hairline).Children(func() {
					ui.Text(c, pointText(labels[i], sets, i, "\n")).FontSize(12).NoWrap()
				})
			})
		})
	})
}

func pointText(label string, sets []series, i int, between string) string {
	if len(sets) == 1 {
		return strings.TrimPrefix(label+": "+shown(sets[0].values[i]), ": ")
	}
	parts := []string{label}
	for _, s := range sets {
		parts = append(parts, s.name+": "+shown(s.values[i]))
	}
	return strings.Join(parts, between)
}

func (v *view) pieChart(c *ui.Context, el *openui.Element) {
	labels, sets := v.chartData(el)
	type part struct {
		label string
		value float64
	}
	var parts []part
	total := 0.0
	for i, label := range labels {
		n := sets[0].values[i]
		if !(n > 0) {
			continue
		}
		total += n
		if len(parts) > maxSeries { // more than there are colors for
			last := &parts[maxSeries]
			last.label = "Other"
			last.value += n
			continue
		}
		parts = append(parts, part{label, n})
	}
	v.frame(c, el, nil, total > 0, func(width float32) {
		both := ui.Row(c).FillWidth().Gap(20).AlignItems(ui.Center)
		if width < 290 {
			both.Column().Gap(14)
		}
		both.Children(func() {
			ui.Box(c).Width(132).Height(132).Shrink(0).Role(ui.RoleImage).Label(cmp.Or(str(el, "title"), "Pie chart")).
				Draw(func(p *ui.Painter, r ui.Rect) {
					from := 0.0
					for i, part := range parts {
						to := from + part.value/total*2*math.Pi
						pad := 0.03
						if len(parts) == 1 {
							pad = 0
						}
						p.FillPath(chart.Sector(r.X+r.W/2, r.Y+r.H/2, 40, 66, chart.Slice{Start: from, End: to, Pad: pad}), v.ink(i))
						from = to
					}
				})
			names := ui.Column(c).Gap(6)
			if width < 290 {
				names.FillWidth()
			} else {
				names.Width(0).Grow(1)
			}
			names.Children(func() {
				for i, part := range parts {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Width(8).Height(8).Radius(2).Background(v.ink(i))
						ui.Text(c, part.label).FontSize(12.5).Width(0).Grow(1).SingleLine()
						ui.Text(c, fmt.Sprintf("%s · %s%%", shown(part.value), grouped(part.value/total*100, 0, false))).
							FontSize(12.5).TextColor(v.pal.Muted).NoWrap()
					})
				}
			})
		})
	})
}
