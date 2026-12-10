package server

import (
	"io"
	"strings"
	"testing"

	"github.com/emersion/go-message"
)

// Every name the listing can produce must be found again by the download
// lookup, including the fallbacks for forwarded mail and unnamed images.
func TestFindAttachmentPartByListedName(t *testing.T) {
	raw := strings.ReplaceAll(`Content-Type: multipart/mixed; boundary=b

--b
Content-Type: text/plain

body
--b
Content-Type: application/pdf
Content-Disposition: attachment; filename="report.pdf"

PDFDATA
--b
Content-Type: message/rfc822

Subject: original

ORIGINAL
--b
Content-Type: image/png
Content-Id: <logo@x y>

PNGDATA
--b--
`, "\n", "\r\n")
	for name, want := range map[string]string{
		"report.pdf":            "PDFDATA",
		"forwarded-message.eml": "ORIGINAL",
		"inline-logo_x_y.png":   "PNGDATA",
	} {
		e, err := message.Read(strings.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		p := findAttachmentPart(e, name)
		if p == nil {
			t.Errorf("%s: not found", name)
			continue
		}
		b, _ := io.ReadAll(p.Body)
		if !strings.Contains(string(b), want) {
			t.Errorf("%s: got %q, want it to contain %q", name, b, want)
		}
	}
}
