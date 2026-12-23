#import <AppKit/AppKit.h>

long pgp_clipboard_change_count(void) {
    return (long)[[NSPasteboard generalPasteboard] changeCount];
}
