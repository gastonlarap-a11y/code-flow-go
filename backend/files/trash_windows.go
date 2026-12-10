//go:build windows

package files

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// shFileOpStruct is SHFILEOPSTRUCTW (shellapi.h), laid out as the compiler lays out the C struct.
type shFileOpStruct struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

const (
	foDelete          = 0x0003
	fofSilent         = 0x0004
	fofNoConfirmation = 0x0010
	fofAllowUndo      = 0x0040
	fofNoErrorUI      = 0x0400
)

var procSHFileOperationW = windows.NewLazySystemDLL("shell32.dll").NewProc("SHFileOperationW")

// moveToTrash sends an absolute path to the Recycle Bin (FILE-021): a delete with FOF_ALLOWUNDO,
// which is the shell's own way of saying "to the Recycle Bin", and no dialog of its own — the
// explorer has already asked.
func moveToTrash(path string) error {
	// pFrom is a list ended by an empty string: the path, then two NULs.
	from, err := windows.UTF16FromString(path)
	if err != nil {
		return fmt.Errorf("could not move to the Recycle Bin: %w", err)
	}
	from = append(from, 0)
	op := shFileOpStruct{
		wFunc:  foDelete,
		pFrom:  &from[0],
		fFlags: fofAllowUndo | fofNoConfirmation | fofSilent | fofNoErrorUI,
	}
	code, _, _ := procSHFileOperationW.Call(uintptr(unsafe.Pointer(&op))) //nolint:gosec // G103: the one way to hand a Win32 call its struct
	if code != 0 {
		return fmt.Errorf("could not move to the Recycle Bin (shell error %#x)", code)
	}
	if op.fAnyOperationsAborted != 0 {
		return fmt.Errorf("moving %s to the Recycle Bin was cancelled", path)
	}
	return nil
}
