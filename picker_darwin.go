package main

/*
#cgo CFLAGS: -x objective-c -fblocks
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>
#include <stdlib.h>
#include <string.h>

static char *chooseDirectory(const char *start) {
    __block char *result = NULL;
    // Go calls from a worker. AppKit panels must run on the main thread.
    dispatch_sync(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            NSOpenPanel *panel = [NSOpenPanel openPanel];
            panel.canChooseDirectories = YES;
            panel.canChooseFiles = NO;
            panel.allowsMultipleSelection = NO;
            panel.canCreateDirectories = YES;
            panel.directoryURL = [NSURL fileURLWithPath:[NSString stringWithUTF8String:start] isDirectory:YES];
            NSModalResponse response = [panel runModal];
            if (response == NSModalResponseCancel) {
                result = strdup("");
            } else if (response == NSModalResponseOK && panel.URL.isFileURL) {
                result = strdup(panel.URL.fileSystemRepresentation);
            }
        }
    });
    return result;
}
*/
import "C"

import "unsafe"

func nativeFolder(_ any, start string) (string, error) {
	path := C.CString(start)
	defer C.free(unsafe.Pointer(path))
	selected := C.chooseDirectory(path)
	if selected == nil {
		return "", pickerUnavailable
	}
	defer C.free(unsafe.Pointer(selected))
	return C.GoString(selected), nil
}
