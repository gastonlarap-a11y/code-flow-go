//go:build darwin && cgo

package files

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
#include <stdlib.h>

// cf_trash moves path to the Trash the way Finder does — so Finder's "Put Back" knows where it came
// from — and answers NULL, or the reason it could not, which the caller frees.
static char *cf_trash(const char *path) {
	@autoreleasepool {
		NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path] isDirectory:NO];
		NSError *error = nil;
		if ([[NSFileManager defaultManager] trashItemAtURL:url resultingItemURL:nil error:&error]) {
			return NULL;
		}
		NSString *reason = error.localizedDescription ?: @"unknown error";
		return strdup(reason.UTF8String);
	}
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

// moveToTrash moves an absolute path to the user's Trash with NSFileManager (FILE-021): no
// permission to control Finder is asked for, and the item can be put back.
func moveToTrash(path string) error {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	if reason := C.cf_trash(cPath); reason != nil {
		defer C.free(unsafe.Pointer(reason))
		return errors.New("could not move to the Trash: " + C.GoString(reason))
	}
	return nil
}
