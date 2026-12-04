package ui

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/colboycolinmeeks/kooperfile/internal/config"
	"github.com/colboycolinmeeks/kooperfile/internal/fsys"
)

// sizeBase is 1000 on macOS, where Finder counts in decimal units since
// 10.6, and 1024 elsewhere, as FreeCommander and Windows Explorer do.
var sizeBase int64 = func() int64 {
	if runtime.GOOS == "darwin" {
		return 1000
	}
	return 1024
}()

// sizeField formats a file size to fit w cells: "20 KB" style, or with
// exact set FreeCommander's "20,457" (falling back to the short form when
// the number does not fit).
func sizeField(n int64, w int, exact bool) string {
	if exact {
		if s := commas(uint64(max(n, 0))); width(s) <= w {
			return padLeft(s, w)
		}
	}
	return padLeft(human(n), w)
}

// human gives a size as Finder shows it: 417 B, 20 KB, 5.5 MB, 1.3 TB.
// Kilobytes are whole numbers; larger units have one decimal place.
func human(n int64) string {
	if n < sizeBase {
		return fmt.Sprintf("%d B", n)
	}
	f := float64(n) / float64(sizeBase)
	units := []string{"KB", "MB", "GB", "TB", "PB", "EB"}
	for i, u := range units {
		// Move up a unit rather than show "1000 KB" or "999.96 MB".
		if f < 999.5 && (i == 0 || f < 999.95) || i == len(units)-1 {
			if i == 0 {
				return fmt.Sprintf("%.0f %s", f, u)
			}
			return fmt.Sprintf("%.1f %s", f, u)
		}
		f /= float64(sizeBase)
	}
	return ""
}

// commas formats n as 1,234,567.
func commas(n uint64) string {
	s := strconv.FormatUint(n, 10)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

// dateWidth is how many cells the date column needs.
func dateWidth(format string) int {
	if format == config.DateISO {
		return 10
	}
	return 8
}

// fmtDate formats a date in the configured style.
// DOS-COMPAT: the original used two-digit years (06-24-93). That is kept as
// the default for the look; choose "iso" in setup for four-digit years.
func fmtDate(t time.Time, format string) string {
	switch format {
	case config.DateDMY:
		return t.Format("02-01-06")
	case config.DateISO:
		return t.Format("2006-01-02")
	default:
		return t.Format("01-02-06")
	}
}

// fmtTime gives the time of day in 12 or 24 hour form, 8 cells wide.
func fmtTime(t time.Time, h24 bool) string {
	if h24 {
		return t.Format("15:04:05")
	}
	return t.Format("03:04 pm")
}

// fmtName lays a file name out in w cells. When it fits the DOS 8.3 shape
// the extension is aligned in its own column, as Stereo Shell did:
//
//	CHANGES .TXT
//	FILE_ID .DIZ
//
// Longer names are shown whole, or clipped with "~".
func fmtName(e fsys.Entry, w int) string {
	ext := e.Ext()
	base := e.Base()
	bw := w - 4
	if ext != "" && width(ext) <= 3 && width(base) <= bw && bw >= 1 {
		return pad(base, bw) + "." + pad(ext, 3)
	}
	return pad(e.Name, w)
}
