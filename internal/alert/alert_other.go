//go:build !windows

package alert

import "fmt"

func playAlertSound() {
	fmt.Print("\a")
}

func showAlertToast(message, photo string) {
	fmt.Print("\a")
}

// ShowPopup shows message in a blocking popup where the platform supports one.
func ShowPopup(message string) {
	fmt.Print("\a")
}
