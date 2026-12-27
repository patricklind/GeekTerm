package app

/*
#cgo LDFLAGS: -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>

// Writes the languages with a line end after each. Returns how much it wrote.
static int languages(char *out, int size) {
	CFArrayRef all = CFLocaleCopyPreferredLanguages();
	if (all == NULL) return 0;
	int used = 0;
	for (CFIndex i = 0; i < CFArrayGetCount(all); i++) {
		char one[64];
		if (!CFStringGetCString(CFArrayGetValueAtIndex(all, i), one, sizeof one, kCFStringEncodingUTF8)) continue;
		int n = (int)strlen(one);
		if (used + n + 1 > size) break;
		memcpy(out + used, one, n);
		out[used + n] = '\n';
		used += n + 1;
	}
	CFRelease(all);
	return used;
}
*/
import "C"

import (
	"strings"
	"unsafe"
)

func preferredLanguages() []string {
	b := make([]byte, 1024)
	n := C.languages((*C.char)(unsafe.Pointer(&b[0])), C.int(len(b)))
	return strings.Fields(string(b[:n]))
}
