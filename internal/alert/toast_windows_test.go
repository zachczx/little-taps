package alert

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestToastXML(t *testing.T) {
	var toast struct {
		Launch string   `xml:"launch,attr"`
		Texts  []string `xml:"visual>binding>text"`
		Images []struct {
			Src       string `xml:"src,attr"`
			Placement string `xml:"placement,attr"`
		} `xml:"visual>binding>image"`
		Action struct {
			Content   string `xml:"content,attr"`
			Arguments string `xml:"arguments,attr"`
		} `xml:"actions>action"`
	}
	text := toastXML(`Attendance stopped: "a" & <b>`, `C:\Users\A B\toast-icon.png`, `D:\Photos & more\2026\a#1.jpg`, true)
	if err := xml.Unmarshal([]byte(text), &toast); err != nil {
		t.Fatalf("%v in %s", err, text)
	}
	if len(toast.Texts) != 2 || toast.Texts[0] != "Attendance stopped" || toast.Texts[1] != `"a" & <b>` {
		t.Errorf("wrong text: %q", toast.Texts)
	}
	if len(toast.Images) != 2 || toast.Images[0].Src != "file:///D:/Photos%20&%20more/2026/a%231.jpg" || toast.Images[0].Placement != "" ||
		toast.Images[1].Src != "file:///C:/Users/A%20B/toast-icon.png" || toast.Images[1].Placement != "appLogoOverride" {
		t.Errorf("wrong pictures: %+v", toast.Images)
	}
	if share := fileURL(`\\nas\photos\a b.jpg`); share != "file://nas/photos/a%20b.jpg" {
		t.Errorf("wrong address for a network share: %q", share)
	}
	if !IsOpenLink(toast.Launch) || !IsOpenLink(toast.Action.Arguments) || toast.Action.Content != "Open Little Taps" {
		t.Errorf("toast does not open the app: %+v", toast)
	}
	if plain := toastXML("Done.", "", "", false); strings.Contains(plain, "<action") || strings.Contains(plain, openURL) || strings.Contains(plain, "<image") {
		t.Errorf("a toast offers an app or icon that is not there: %s", plain)
	}
}
