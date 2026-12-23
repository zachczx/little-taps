package alert

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/xml"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"little-taps/internal/proc"

	"golang.org/x/sys/windows/registry"
)

//go:embed icon.png
var toastIcon []byte

const (
	appID         = "LittleTaps"
	appName       = "Little Taps"
	classesKey    = `Software\Classes\`
	desktopBinary = "little-taps.exe"
)

func showAlertToast(message, photo string) {
	icon, err := writeToastIcon()
	if err != nil {
		icon = ""
	}
	// An unregistered app ID shows no toast at all, so that error counts.
	if err := registerToastApp(icon); err != nil {
		playAlertSound()
		return
	}
	canOpen := registerOpenLink(desktopApp()) == nil

	const script = `[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] > $null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] > $null
$ErrorActionPreference = 'Stop'
$xml = [Windows.Data.Xml.Dom.XmlDocument]::new()
$xml.LoadXml($env:LITTLE_TAPS_TOAST_XML)
$toast = [Windows.UI.Notifications.ToastNotification]::new($xml)
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('` + appID + `').Show($toast)`

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	cmd.Env = append(os.Environ(), "LITTLE_TAPS_TOAST_XML="+toastXML(message, icon, photo, canOpen))
	proc.HideWindow(cmd)
	if err := cmd.Run(); err != nil {
		playAlertSound()
	}
}

// toastXML is a ToastGeneric notification. icon and photo are the full paths of
// pictures, or empty for none; the photo is shown under the text. With canOpen, a
// click or its button opens the desktop app.
func toastXML(message, icon, photo string, canOpen bool) string {
	title, detail := splitMessage(message)
	var out strings.Builder
	out.WriteString("<toast")
	if canOpen {
		out.WriteString(` activationType="protocol" launch="` + openURL + `"`)
	}
	out.WriteString(`><visual><binding template="ToastGeneric">`)
	for _, text := range []string{title, detail} {
		if text != "" {
			out.WriteString("<text>" + escapeXML(text) + "</text>")
		}
	}
	if photo != "" {
		out.WriteString(`<image alt="A photo this run saved" src="` + escapeXML(fileURL(photo)) + `"/>`)
	}
	if icon != "" {
		out.WriteString(`<image placement="appLogoOverride" src="` + escapeXML(fileURL(icon)) + `"/>`)
	}
	out.WriteString("</binding></visual>")
	if canOpen {
		out.WriteString(`<actions><action content="Open Little Taps" activationType="protocol" arguments="` + openURL + `"/></actions>`)
	}
	out.WriteString("</toast>")
	return out.String()
}

// fileURL is the file: address of a full path, on a drive or a network share.
func fileURL(path string) string {
	path = filepath.ToSlash(path)
	if share, ok := strings.CutPrefix(path, "//"); ok {
		host, rest, _ := strings.Cut(share, "/")
		return (&url.URL{Scheme: "file", Host: host, Path: "/" + rest}).String()
	}
	return (&url.URL{Scheme: "file", Path: "/" + path}).String()
}

func escapeXML(text string) string {
	var out bytes.Buffer
	_ = xml.EscapeText(&out, []byte(text))
	return out.String()
}

// writeToastIcon puts the icon in the user's local app data, since Windows
// reads it from a file, and returns its path.
func writeToastIcon() (string, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(root, appName, "toast-icon.png")
	if saved, err := os.ReadFile(path); err == nil && bytes.Equal(saved, toastIcon) {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	return path, os.WriteFile(path, toastIcon, 0o600)
}

func registerToastApp(icon string) error {
	values := map[string]string{"DisplayName": appName}
	if icon != "" {
		values["IconUri"] = icon
	}
	return setClassValues(`AppUserModelId\`+appID, values)
}

// registerOpenLink makes little-taps: links open app, which the current user's
// registry allows without administrator rights.
func registerOpenLink(app string) error {
	if app == "" {
		return os.ErrNotExist
	}
	scheme := strings.TrimSuffix(openScheme, ":")
	if err := setClassValues(scheme, map[string]string{"": "URL:" + appName, "URL Protocol": ""}); err != nil {
		return err
	}
	return setClassValues(scheme+`\shell\open\command`, map[string]string{"": `"` + app + `" "%1"`})
}

func setClassValues(path string, values map[string]string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, classesKey+path, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	for name, value := range values {
		if err := key.SetStringValue(name, value); err != nil {
			return err
		}
	}
	return nil
}

// desktopApp is the path of little-taps.exe, which is this program or sits
// beside the CLI, or "" when it is not there.
func desktopApp() string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	app := filepath.Join(filepath.Dir(self), desktopBinary)
	if info, err := os.Stat(app); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return app
}
