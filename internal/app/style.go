package app

import (
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-downloader/internal/download"
)

// palette holds the app's own colors: the theme's widgets take theirs from the
// ui.Theme the palette makes, and the cards, tracks and tints use the rest.
type palette struct {
	Dark bool

	Canvas    s.Color
	Sidebar   s.Color
	Card      s.Color
	CardHover s.Color
	Border    s.Color
	Divider   s.Color
	Track     s.Color
	Curve     s.Color
	CurveGrid s.Color

	Text  s.Color
	Muted s.Color

	Accent        s.Color
	AccentHover   s.Color
	AccentPressed s.Color
	AccentTint    s.Color
	AccentBorder  s.Color
	OnAccent      s.Color

	// Selection keeps file types and semantic status colors visible.
	SelectionFill s.Color
	SelectionText s.Color

	Success     s.Color
	SuccessTint s.Color
	Danger      s.Color
	DangerTint  s.Color
	OnDanger    s.Color
	Warning     s.Color
	WarningTint s.Color

	Shadow s.Color
}

func paletteFor(dark bool) palette {
	if dark {
		return palette{
			Dark:          true,
			Canvas:        s.Hex("#151B26"),
			Sidebar:       s.Hex("#19212E"),
			Card:          s.Hex("#1F2938"),
			CardHover:     s.Hex("#273346"),
			Border:        s.Hex("#364459"),
			Divider:       s.Hex("#2B3749"),
			Track:         s.Hex("#334157"),
			Curve:         s.Hex("#94B5FF"),
			CurveGrid:     s.Hex("#364459"),
			Text:          s.Hex("#E8EDF5"),
			Muted:         s.Hex("#A2B0C5"),
			Accent:        s.Hex("#94B5FF"),
			AccentHover:   s.Hex("#B0C8FF"),
			AccentPressed: s.Hex("#7EA3F0"),
			AccentTint:    s.Hex("#293A5A"),
			AccentBorder:  s.Hex("#536FAD"),
			OnAccent:      s.Hex("#162746"),
			SelectionFill: s.Hex("#293A5A"),
			SelectionText: s.Hex("#C2D4FF"),
			Success:       s.Hex("#7AD5AD"),
			SuccessTint:   s.Hex("#253F3B"),
			Danger:        s.Hex("#FDA4AF"),
			DangerTint:    s.Hex("#49303D"),
			OnDanger:      s.Hex("#39131D"),
			Warning:       s.Hex("#ECC181"),
			WarningTint:   s.Hex("#433C30"),
			Shadow:        s.RGBA(0, 0, 0, 0.24),
		}
	}
	return palette{
		Canvas:        s.Hex("#F4F6FA"),
		Sidebar:       s.Hex("#EDF1F7"),
		Card:          s.Hex("#FFFFFF"),
		CardHover:     s.Hex("#F0F4FB"),
		Border:        s.Hex("#DCE3ED"),
		Divider:       s.Hex("#EAF0F6"),
		Track:         s.Hex("#E5EAF2"),
		Curve:         s.Hex("#315DCE"),
		CurveGrid:     s.Hex("#DCE3ED"),
		Text:          s.Hex("#1D2A3D"),
		Muted:         s.Hex("#617089"),
		Accent:        s.Hex("#315DCE"),
		AccentHover:   s.Hex("#264DB7"),
		AccentPressed: s.Hex("#20429D"),
		AccentTint:    s.Hex("#E9EFFD"),
		AccentBorder:  s.Hex("#A8BCEB"),
		OnAccent:      s.Hex("#FFFFFF"),
		SelectionFill: s.Hex("#E9EFFD"),
		SelectionText: s.Hex("#244AA8"),
		Success:       s.Hex("#18724F"),
		SuccessTint:   s.Hex("#E6F4ED"),
		Danger:        s.Hex("#B9384B"),
		DangerTint:    s.Hex("#FCECEF"),
		OnDanger:      s.Hex("#FFFFFF"),
		Warning:       s.Hex("#886014"),
		WarningTint:   s.Hex("#FBF1DE"),
		Shadow:        s.RGBA(34, 54, 88, 0.08),
	}
}

// theme makes the ui.Theme the widgets use.
func (p palette) theme() *ui.Theme {
	t := ui.LightTheme()
	if p.Dark {
		t = ui.DarkTheme()
	}
	t.Background = p.Canvas
	t.Surface = p.Card
	t.SurfaceHover = p.CardHover
	t.SurfacePressed = p.Track
	t.Border = p.Border
	t.Text = p.Text
	t.TextMuted = p.Muted
	t.Accent = p.Accent
	t.AccentHover = p.AccentHover
	t.AccentPressed = p.AccentPressed
	t.AccentText = p.OnAccent
	t.Danger = p.Danger
	t.Warning = p.Warning
	t.Success = p.Success
	t.Selection = s.RGBA(p.Accent.R, p.Accent.G, p.Accent.B, 0.26)
	t.Focus = s.RGBA(p.Accent.R, p.Accent.G, p.Accent.B, 0.50)
	t.Scrollbar = s.RGBA(p.Muted.R, p.Muted.G, p.Muted.B, 0.45)
	t.ScrollbarWidth = 8
	t.Radius = 8
	t.Spacing = 4
	t.FontSize = 14
	if p.Dark {
		t.Inverse = s.Hex("#E8EDF5")
		t.InverseText = s.Hex("#1D2A3D")
	} else {
		t.Inverse = s.Hex("#25334A")
		t.InverseText = s.Hex("#F4F6FA")
	}
	return t
}

// fileKind names a file's type and colors its tile in the list. The dark
// theme uses lighter inks so the letters stay readable on the dark card.
func fileKind(name string, dark bool) (label string, fg, bg s.Color) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	label = strings.ToUpper(ext)
	if len(label) > 4 {
		label = label[:4]
	}
	ink := func(lightHex, darkHex string) s.Color {
		if dark {
			return s.Hex(darkHex)
		}
		return s.Hex(lightHex)
	}
	var color s.Color
	switch ext {
	case "zip", "rar", "7z", "tar", "gz", "bz2", "xz", "zst":
		color = ink("#4C6E8A", "#9BBFD8")
	case "mp4", "mkv", "mov", "avi", "webm", "flv", "m4v", "ts":
		color = ink("#8A5C45", "#D3A488")
	case "mp3", "flac", "wav", "ogg", "m4a", "aac", "opus":
		color = ink("#A9645A", "#DFA39A")
	case "png", "jpg", "jpeg", "gif", "webp", "svg", "bmp", "heic", "avif":
		color = ink("#4F7A5E", "#9CC7A8")
	case "pdf":
		label, color = "PDF", ink("#B04A38", "#E8927E")
	case "doc", "docx", "xls", "xlsx", "ppt", "pptx", "txt", "md", "csv", "rtf":
		color = ink("#9C6A14", "#D9B168")
	case "exe", "msi", "dmg", "pkg", "deb", "rpm", "apk", "appimage":
		color = ink("#4E7378", "#9DC5CA")
	case "json", "js", "tsx", "go", "py", "html", "css", "xml", "yml", "yaml", "toml":
		label, color = "DEV", ink("#6B7280", "#A9B1BC")
	default:
		if label == "" {
			label = "FILE"
		}
		color = ink("#6B7280", "#A9B1BC")
	}
	alpha := float32(0.13)
	if dark {
		alpha = 0.22
	}
	return label, color, s.RGBA(color.R, color.G, color.B, alpha)
}

// iconButton builds a compact icon-only button with a name for the screen
// reader and the tooltip.
func (a *app) iconButton(p palette, label string, icon *ui.SVG, disabled bool, onClick func()) ui.Element {
	b := ui.ButtonBase().Style(s.Width(32), s.Height(32), s.Align(s.Center), s.Justify(s.Center), s.Radius(7),
		s.Cursor(s.CursorPointer)).Label(label).Tooltip(label)
	b.Disabled(disabled)
	b.Style(s.TextColor(p.Muted))
	if disabled {
		b.Style(ui.LiveOpacity(0.35))
	}
	if !disabled && onClick != nil {
		b.OnClick(a.action(onClick))
	}
	if !disabled {
		b.Style(s.Hover(s.Background(p.Track), s.TextColor(p.Text)))
	}
	b.Children(func() {
		ui.Icon(icon).Style(s.FontSize(16))
	})
	return b
}

// smallButton is a compact secondary action for toolbars and the sidebar.
func smallButton(label string) ui.Element {
	return ui.Button(label).Style(s.FontSize(12), s.Padding(6, 10), s.Radius(7))
}

// statusColors are shared by badges and progress bars in either view.
func statusColors(p palette, it download.Item) (fg, bg s.Color) {
	fg, bg = p.Accent, p.AccentTint
	switch it.State {
	case download.StateQueued:
		fg, bg = p.Muted, p.Track
	case download.StatePaused:
		fg, bg = p.Warning, p.WarningTint
	case download.StateCompleted:
		fg, bg = p.Success, p.SuccessTint
	case download.StateFailed:
		fg, bg = p.Danger, p.DangerTint
	}
	if it.Missing {
		fg, bg = p.Warning, p.WarningTint
	}
	return
}

func statusBadge(p palette, it download.Item) ui.Element {
	text := stateLabel(it.State)
	if it.QueuePosition > 0 {
		text = "排队 " + numberLabel(it.QueuePosition)
	}
	fg, bg := statusColors(p, it)
	if it.Missing {
		text = "文件缺失"
	}
	return ui.Badge(text).Style(s.Background(bg), s.TextColor(fg), s.FontSize(11), s.Padding(3, 8))
}

// Keep the native progress widget's indeterminate animation and accessibility.
func progressBar(p palette, item ui.Reader[download.Item]) ui.Element {
	return ui.ProgressBar(func() float64 { return progressValue(item.Get()) }).
		Style(s.Background(p.Track), s.TextColor(func() s.Color {
			fg, _ := statusColors(p, item.Get())
			return fg
		}),
			s.Grow(1), s.Height(4), s.MinHeight(4), s.NoShrink(true)).
		Label(func() string {
			it := item.Get()
			if it.State == download.StateFailed {
				return "下载失败：" + it.FileName
			}
			return "下载进度 " + it.FileName
		})
}

// sectionLabel is a quiet caption for the sidebar's utility controls.
func sectionLabel(p palette, text string) ui.Element {
	return ui.Text(text).Style(s.FontSize(12), s.TextColor(p.Muted))
}

// segmented is a segmented control with the app's look. With icons set, the
// segments show them instead of the labels, which stay for screen readers.
// Filled controls share their width among the segments, as settings forms do.
func (a *app) segmented(labels []string, icons []*ui.SVG, index *int, filled bool, onPick func(int)) {
	p := a.palette
	selected := bind(a, index, func() { onPick(*index) })
	seg := ui.SegmentedBase(selected)
	track := seg.Group.Style(s.Padding(3), s.Radius(9), s.Background(p.Sidebar))
	if filled {
		track.Style(s.Width(s.Fill))
	}
	track.Children(func() {
		for i, label := range labels {
			padding := float32(10)
			if icons != nil {
				padding = 8
			}
			segment := seg.Segment().Style(s.Padding(6, padding), s.Radius(6)).Label(label).Tooltip(label)
			if filled {
				segment.Style(s.Grow(1), s.Justify(s.Center))
			}
			segment.Style(s.Dynamic(func() s.Attr {
				if selected.Get() != i {
					return s.TextColor(p.Muted)
				}
				if p.Dark {
					return s.Of(s.TextColor(p.Accent), s.Background(p.CardHover))
				}
				return s.Of(s.TextColor(p.Accent), s.Background(p.Card), s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: p.Shadow}))
			}))
			segment.Children(func() {
				if icons != nil {
					ui.Icon(icons[i]).Style(s.FontSize(14))
				} else {
					ui.Text(label).Style(s.FontSize(13))
				}
			})
		}
	})
}

// dialog mounts its controls for one opening. Escape and backdrop clicks
// take the same cleanup path as the explicit close button.
func (a *app) dialog(open *bool, dismiss func(), build func()) {
	on := bind(a, open, func() {
		if !*open && dismiss != nil {
			dismiss()
		}
	})
	p := a.palette
	size := ui.Current().Size()
	ui.DialogBase(on, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.4)))
		panel.Style(s.Padding(20), s.Gap(12), s.Background(p.Card), s.Radius(14), s.BorderWidth(1), s.BorderColor(p.Border),
			s.MaxWidth(func() float32 { return size.Get().Width - 40 }),
			s.MaxHeight(func() float32 { return size.Get().Height - 40 }),
			s.Shadow(s.BoxShadow{Y: 10, Blur: 30, Color: s.RGBA(0, 0, 0, 0.3)}))
		build()
	})
}
