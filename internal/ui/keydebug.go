package ui

import (
	"fmt"
	"os"

	gdk "github.com/diamondburned/gotk4/pkg/gdk/v4"
)

// Диагностика хоткеев (§13): при MEMER_KEYDEBUG=1 каждое событие клавиатуры,
// дошедшее до контроллера, и геометрия окна пишутся в stderr. Полезно для
// проверки маршрутизации keyval'ов (какой контроллер что видит) без запуска
// отдельного проба. По умолчанию выключено.
var keyDebugEnabled = os.Getenv("MEMER_KEYDEBUG") != ""

func logKey(where string, keyval uint, state gdk.ModifierType) {
	if !keyDebugEnabled {
		return
	}
	fmt.Fprintf(os.Stderr, "keydbg %-8s 0x%x state=0x%x\n", where, keyval, state)
}

// logNote — служебная строка диагностики (тоже только при MEMER_KEYDEBUG=1).
func logNote(format string, args ...any) {
	if !keyDebugEnabled {
		return
	}
	fmt.Fprintf(os.Stderr, "keydbg "+format+"\n", args...)
}
