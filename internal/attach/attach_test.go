package attach

import (
	"net/http"
	"strings"
	"testing"
)

func TestSafeNamesStayInTheirFolder(t *testing.T) {
	for in, want := range map[string]string{
		"../../.ssh/authorized_keys":      "authorized_keys",
		`C:\Users\x\shot.png`:             "shot.png",
		".env":                            "env",
		"":                                "file",
		"..":                              "file",
		"a\x00b\nc.txt":                   "abc.txt",
		strings.Repeat("x", 200) + ".png": strings.Repeat("x", 96) + ".png",
	} {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAFileOpensInTheBrowserOnlyAsWhatItCanShow(t *testing.T) {
	for _, c := range []struct{ name, data, want string }{
		{"shot.png", "\x89PNG\r\n\x1a\nrest", "image/png"},
		{"report.html", "<!doctype html><p>hi</p>", "text/html; charset=utf-8"},
		{"notes.md", "# Notes", "text/plain; charset=utf-8"},
		{"doc.pdf", "%PDF-1.7\n", "application/pdf"},
		{"data.bin", "\x00\x01\x02", ""},
		{"build.zip", "PK\x03\x04rest", ""},
		// An SVG that starts as XML is neither an image the browser is shown as itself nor text.
		{"chart.svg", `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`, ""},
	} {
		sniffed, _, _ := strings.Cut(http.DetectContentType([]byte(c.data)), ";")
		if got := OpensAs(c.name, sniffed); got != c.want {
			t.Errorf("OpensAs(%s, %s) = %q, want %q", c.name, sniffed, got, c.want)
		}
	}
}
