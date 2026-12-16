// Package systemtheme reads the Windows app light/dark setting.
package systemtheme

import (
	"golang.org/x/sys/windows/registry"
)

// Mode returns "light" or "dark" for apps (AppsUseLightTheme).
// Dark is the fallback when the registry value cannot be read.
func Mode() string {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`,
		registry.QUERY_VALUE)
	if err != nil {
		return "dark"
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	if err != nil {
		return "dark"
	}
	if v == 0 {
		return "dark"
	}
	return "light"
}
