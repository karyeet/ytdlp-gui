package main

/*
#cgo LDFLAGS: -lole32 -lshell32 -luuid
#define COBJMACROS
#include <windows.h>
#include <shobjidl.h>

// Keep the whole COM apartment lifetime on one OS thread.
static HRESULT chooseDirectory(uintptr_t owner, const WCHAR *start, WCHAR **path) {
    HRESULT hr = CoInitializeEx(NULL, COINIT_APARTMENTTHREADED | COINIT_DISABLE_OLE1DDE);
    if (FAILED(hr)) return hr;

    IFileOpenDialog *dialog = NULL;
    IShellItem *initial = NULL, *selected = NULL;
    FILEOPENDIALOGOPTIONS flags;
    hr = CoCreateInstance(&CLSID_FileOpenDialog, NULL, CLSCTX_INPROC_SERVER,
                          &IID_IFileOpenDialog, (void **)&dialog);
    if (FAILED(hr)) goto done;
    hr = IFileOpenDialog_GetOptions(dialog, &flags);
    if (FAILED(hr)) goto done;
    hr = IFileOpenDialog_SetOptions(dialog, flags | FOS_PICKFOLDERS |
            FOS_FORCEFILESYSTEM | FOS_PATHMUSTEXIST | FOS_NOCHANGEDIR | FOS_DONTADDTORECENT);
    if (FAILED(hr)) goto done;
    // The previous folder may have been deleted between sessions.
    if (SUCCEEDED(SHCreateItemFromParsingName(start, NULL, &IID_IShellItem, (void **)&initial)))
        IFileOpenDialog_SetFolder(dialog, initial);

    hr = IFileOpenDialog_Show(dialog, (HWND)owner);
    if (hr == HRESULT_FROM_WIN32(ERROR_CANCELLED)) {
        hr = S_OK;
        goto done;
    }
    if (FAILED(hr)) goto done;
    hr = IFileOpenDialog_GetResult(dialog, &selected);
    if (SUCCEEDED(hr))
        hr = IShellItem_GetDisplayName(selected, SIGDN_FILESYSPATH, path);
done:
    if (selected) IShellItem_Release(selected);
    if (initial) IShellItem_Release(initial);
    if (dialog) IFileOpenDialog_Release(dialog);
    CoUninitialize();
    return hr;
}
*/
import "C"

import (
	"fyne.io/fyne/v2/driver"
	"golang.org/x/sys/windows"
	"unsafe"
)

func nativeFolder(owner any, start string) (string, error) {
	parent, ok := owner.(driver.WindowsWindowContext)
	if !ok {
		return "", pickerUnavailable
	}
	initial, err := windows.UTF16PtrFromString(start)
	if err != nil {
		return "", err
	}
	var path *C.WCHAR
	hr := C.chooseDirectory(C.uintptr_t(parent.HWND), (*C.WCHAR)(unsafe.Pointer(initial)), &path)
	if hr < 0 {
		return "", pickerUnavailable
	}
	if path == nil {
		return "", nil
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(path))
	return windows.UTF16PtrToString((*uint16)(unsafe.Pointer(path))), nil
}
