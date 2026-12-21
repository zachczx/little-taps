//go:build !windows

package main

import "fmt"

func playAlertSound() {
	fmt.Print("\a")
}

func showAlertToast(message string) {
	fmt.Print("\a")
}

func showAlertPopup(message string) {
	fmt.Print("\a")
}
