package alert

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"small-app-scraper/internal/proc"
)

var (
	user32      = syscall.NewLazyDLL("user32.dll")
	messageBeep = user32.NewProc("MessageBeep")
	messageBox  = user32.NewProc("MessageBoxW")
)

func playAlertSound() {
	// MB_ICONWARNING uses the user's configured Windows warning sound.
	messageBeep.Call(0x30)
}

func showAlertToast(message string) {
	const script = `$title = 'Small Wonder Scraper'
$body = $env:SMALL_WONDER_TOAST_MESSAGE
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] > $null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] > $null
$xml = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02)
$nodes = $xml.GetElementsByTagName('text')
$nodes.Item(0).AppendChild($xml.CreateTextNode($title)) > $null
$nodes.Item(1).AppendChild($xml.CreateTextNode($body)) > $null
$toast = [Windows.UI.Notifications.ToastNotification]::new($xml)
$appId = 'SmallWonderScraper'
$reg = 'HKCU:\Software\Classes\AppUserModelId\' + $appId
if (-not (Test-Path $reg)) { New-Item -Path $reg -Force > $null }
Set-ItemProperty -Path $reg -Name 'DisplayName' -Value $title -Force
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($appId).Show($toast)`

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	cmd.Env = append(os.Environ(), "SMALL_WONDER_TOAST_MESSAGE="+message)
	proc.HideWindow(cmd)
	if err := cmd.Run(); err != nil {
		playAlertSound()
	}
}

// ShowPopup shows message in a blocking popup where the platform supports one.
func ShowPopup(message string) {
	text, err := syscall.UTF16PtrFromString(message)
	if err != nil {
		return
	}
	title, err := syscall.UTF16PtrFromString("Small Wonder scraper")
	if err != nil {
		return
	}
	// MB_OK | MB_ICONWARNING. The popup is shown only when explicitly selected.
	messageBox.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 0x30)
	runtime.KeepAlive(text)
	runtime.KeepAlive(title)
}
