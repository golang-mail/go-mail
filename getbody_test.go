package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/emersion/go-message"
)

func parseMIME(t *testing.T, raw string) *message.Entity {
	t.Helper()
	e, err := message.Read(strings.NewReader(strings.ReplaceAll(raw, "\n", "\r\n")))
	if err != nil && e == nil {
		t.Fatalf("parse: %v", err)
	}
	return e
}

func TestGetBodyMIMECombinations(t *testing.T) {
	tests := []struct {
		name        string
		raw         string
		wantCT      string
		wantIn      []string // substrings the body must contain
		wantNotIn   []string // substrings the body must not contain
		wantAttachs []string
	}{
		{
			name: "attached html file stays out of the body",
			raw: `Content-Type: multipart/mixed; boundary=b

--b
Content-Type: text/html

<p>main</p>
--b
Content-Type: text/html; name="page.html"
Content-Disposition: attachment; filename="page.html"

<p>ATTACHED PAGE</p>
--b--
`,
			wantCT: "text/html", wantIn: []string{"main"}, wantNotIn: []string{"ATTACHED PAGE"},
			wantAttachs: []string{"page.html"},
		},
		{
			name: "attached txt next to html is listed",
			raw: `Content-Type: multipart/mixed; boundary=b

--b
Content-Type: text/html

<p>hello</p>
--b
Content-Type: text/plain; name="log.txt"
Content-Disposition: attachment; filename="log.txt"

LOG LINE
--b--
`,
			wantCT: "text/html", wantNotIn: []string{"LOG LINE"}, wantAttachs: []string{"log.txt"},
		},
		{
			name: "attached txt next to plain text is not appended",
			raw: `Content-Type: multipart/mixed; boundary=b

--b
Content-Type: text/plain

see log
--b
Content-Type: text/plain
Content-Disposition: attachment; filename="log.txt"

LOG LINE
--b--
`,
			wantCT: "text/plain", wantIn: []string{"see log"}, wantNotIn: []string{"LOG LINE"},
			wantAttachs: []string{"log.txt"},
		},
		{
			name: "filename only in Content-Disposition",
			raw: `Content-Type: multipart/mixed; boundary=b

--b
Content-Type: text/plain

see attached
--b
Content-Type: application/pdf
Content-Disposition: attachment; filename="report.pdf"
Content-Transfer-Encoding: base64

JVBERi0=
--b--
`,
			wantCT: "text/plain", wantAttachs: []string{"report.pdf"},
		},
		{
			name: "forwarded message as attachment",
			raw: `Content-Type: multipart/mixed; boundary=b

--b
Content-Type: text/plain

fwd below
--b
Content-Type: message/rfc822

From: a@example.com
Subject: original
Content-Type: text/plain

ORIGINAL BODY
--b--
`,
			wantCT: "text/plain", wantIn: []string{"fwd below"}, wantNotIn: []string{"ORIGINAL BODY"},
			wantAttachs: []string{"forwarded-message.eml"},
		},
		{
			name: "unreferenced cid image is listed",
			raw: `Content-Type: multipart/mixed; boundary=b

--b
Content-Type: text/plain

photo attached
--b
Content-Type: image/jpeg; name="IMG_1.jpg"
Content-Disposition: inline; filename="IMG_1.jpg"
Content-Id: <img1@apple>
Content-Transfer-Encoding: base64

/9j/
--b--
`,
			wantCT: "text/plain", wantAttachs: []string{"IMG_1.jpg"},
		},
		{
			name: "referenced cid image is inlined, not listed",
			raw: `Content-Type: multipart/related; boundary=b

--b
Content-Type: text/html

<img src="cid:logo@x">
--b
Content-Type: image/png
Content-Id: <logo@x>
Content-Transfer-Encoding: base64

iVBORw0=
--b--
`,
			wantCT: "text/html", wantIn: []string{"data:image/png;base64,"}, wantNotIn: []string{"cid:logo@x"},
			wantAttachs: nil,
		},
		{
			name: "calendar mail prefers html and lists the ics",
			raw: `Content-Type: multipart/mixed; boundary=m

--m
Content-Type: multipart/alternative; boundary=a

--a
Content-Type: text/plain

plain invite text
--a
Content-Type: text/html

<b>html invite</b>
--a
Content-Type: text/calendar; method=REQUEST

BEGIN:VCALENDAR
METHOD:REQUEST
END:VCALENDAR
--a--
--m
Content-Type: application/ics; name="invite.ics"
Content-Disposition: attachment; filename="invite.ics"

BEGIN:VCALENDAR
END:VCALENDAR
--m--
`,
			wantCT: "text/calendar", wantIn: []string{"<b>html invite</b>", "BEGIN:VCALENDAR"},
			wantNotIn: []string{"plain invite text"}, wantAttachs: []string{"invite.ics"},
		},
		{
			name: "ics attachment renders the event and is downloadable",
			raw: `Content-Type: multipart/mixed; boundary=b

--b
Content-Type: text/plain

FYI
--b
Content-Type: text/calendar; name="event.ics"
Content-Disposition: attachment; filename="event.ics"

BEGIN:VCALENDAR
END:VCALENDAR
--b--
`,
			wantCT: "text/calendar", wantIn: []string{"FYI", "BEGIN:VCALENDAR"}, wantAttachs: []string{"event.ics"},
		},
		{
			name: "plain alternative of html is not shown",
			raw: `Content-Type: multipart/alternative; boundary=a

--a
Content-Type: text/plain

plain version
--a
Content-Type: text/html

<p>html version</p>
--a--
`,
			wantCT: "text/html", wantIn: []string{"html version"}, wantNotIn: []string{"plain version"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			body, ct, atts := getBody(parseMIME(t, tc.raw))
			if ct != tc.wantCT {
				t.Errorf("content type = %q, want %q", ct, tc.wantCT)
			}
			for _, s := range tc.wantIn {
				if !strings.Contains(body, s) {
					t.Errorf("body missing %q: %q", s, body)
				}
			}
			for _, s := range tc.wantNotIn {
				if strings.Contains(body, s) {
					t.Errorf("body should not contain %q: %q", s, body)
				}
			}
			if !slices.Equal(atts, tc.wantAttachs) {
				t.Errorf("attachments = %q, want %q", atts, tc.wantAttachs)
			}
		})
	}
}
