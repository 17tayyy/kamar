package main

import "golang.org/x/sys/windows"

// languages are those Windows shows itself in, the one the user chose first.
func languages() []string {
	names, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil {
		return nil
	}
	return names
}
