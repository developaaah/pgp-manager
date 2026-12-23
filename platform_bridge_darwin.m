#import <Cocoa/Cocoa.h>
#import <Foundation/Foundation.h>
#include "_cgo_export.h"

@interface PGPServiceDelegate : NSObject
@end

static void fireTextService(NSString* action, NSPasteboard* pb) {
    NSString* text = [pb stringForType:NSPasteboardTypeString];
    if (!text || text.length == 0) return;
    pgpGoServiceFired((char*)[action UTF8String], (char*)[text UTF8String]);
}

static void fireFileService(NSString* action, NSPasteboard* pb) {
    NSArray<NSURL*>* urls = [pb readObjectsForClasses:@[[NSURL class]]
                                              options:@{NSPasteboardURLReadingFileURLsOnlyKey: @YES}];
    NSMutableArray<NSString*>* paths = [NSMutableArray array];
    for (NSURL* url in urls) {
        if (!url.path || url.path.length == 0) continue;
        [paths addObject:url.path];
    }
    if (paths.count == 0) return;
    // Newline-joined, so newlines in file names are not supported.
    NSString* joined = [paths componentsJoinedByString:@"\n"];
    pgpGoFileServiceFired((char*)[action UTF8String], (char*)[joined UTF8String]);
}

@implementation PGPServiceDelegate

- (void)handlePGPImportKey:(NSPasteboard*)pb userData:(NSString*)ud error:(NSString**)err {
    fireTextService(@"import-key", pb);
}
- (void)handlePGPEncrypt:(NSPasteboard*)pb userData:(NSString*)ud error:(NSString**)err {
    fireTextService(@"encrypt-text", pb);
}
- (void)handlePGPDecrypt:(NSPasteboard*)pb userData:(NSString*)ud error:(NSString**)err {
    fireTextService(@"decrypt-text", pb);
}
- (void)handlePGPSign:(NSPasteboard*)pb userData:(NSString*)ud error:(NSString**)err {
    fireTextService(@"sign-text", pb);
}
- (void)handlePGPVerify:(NSPasteboard*)pb userData:(NSString*)ud error:(NSString**)err {
    fireTextService(@"verify-text", pb);
}

- (void)handlePGPEncryptFile:(NSPasteboard*)pb userData:(NSString*)ud error:(NSString**)err {
    fireFileService(@"encrypt-file", pb);
}
- (void)handlePGPDecryptFile:(NSPasteboard*)pb userData:(NSString*)ud error:(NSString**)err {
    fireFileService(@"decrypt-file", pb);
}
- (void)handlePGPSignFile:(NSPasteboard*)pb userData:(NSString*)ud error:(NSString**)err {
    fireFileService(@"sign-file", pb);
}
- (void)handlePGPVerifyFile:(NSPasteboard*)pb userData:(NSString*)ud error:(NSString**)err {
    fireFileService(@"verify-file", pb);
}

@end

@interface PGPTrayDelegate : NSObject
- (void)openApp:(id)sender;
- (void)encryptClipboard:(id)sender;
- (void)signClipboard:(id)sender;
- (void)decryptClipboard:(id)sender;
- (void)verifyClipboard:(id)sender;
- (void)importClipboard:(id)sender;
- (void)quitApp:(id)sender;
@end

@implementation PGPTrayDelegate
- (void)openApp:(id)sender          { pgpGoTrayAction((char*)"open"); }
- (void)encryptClipboard:(id)sender { pgpGoTrayAction((char*)"encrypt-clipboard"); }
- (void)signClipboard:(id)sender    { pgpGoTrayAction((char*)"sign-clipboard"); }
- (void)decryptClipboard:(id)sender { pgpGoTrayAction((char*)"decrypt-clipboard"); }
- (void)verifyClipboard:(id)sender  { pgpGoTrayAction((char*)"verify-clipboard"); }
- (void)importClipboard:(id)sender  { pgpGoTrayAction((char*)"import-clipboard"); }
- (void)quitApp:(id)sender          { pgpGoTrayAction((char*)"quit"); }
@end

static PGPServiceDelegate* _serviceDelegate = nil;
static PGPTrayDelegate*    _trayDelegate    = nil;
static NSStatusItem*       _statusItem      = nil;

static NSMenuItem* _itEncrypt = nil;
static NSMenuItem* _itSign    = nil;
static NSMenuItem* _itDecrypt = nil;
static NSMenuItem* _itVerify  = nil;
static NSMenuItem* _itImport  = nil;
static NSMenuItem* _sepClip   = nil;

void pgp_register_services(void) {
    // Go callbacks arrive on arbitrary threads.
    dispatch_async(dispatch_get_main_queue(), ^{
        _serviceDelegate = [[PGPServiceDelegate alloc] init];
        [NSApp setServicesProvider:_serviceDelegate];
        NSUpdateDynamicServices();
    });
}

static NSMenuItem* addTrayItem(NSMenu* menu, NSString* title, SEL action) {
    NSMenuItem* item = [[NSMenuItem alloc] initWithTitle:title
                                                  action:action
                                           keyEquivalent:@""];
    item.target = _trayDelegate;
    [menu addItem:item];
    return item;
}

void pgp_setup_tray(const void* iconData, int iconLen) {
    NSData* data = [NSData dataWithBytes:iconData length:iconLen];
    dispatch_async(dispatch_get_main_queue(), ^{
        _trayDelegate = [[PGPTrayDelegate alloc] init];

        // Compiled without ARC: retain the item or the system removes it again.
        _statusItem = [[[NSStatusBar systemStatusBar]
            statusItemWithLength:NSSquareStatusItemLength] retain];

        NSImage* icon = [[NSImage alloc] initWithData:data];
        [icon setSize:NSMakeSize(16, 16)];
        [icon setTemplate:YES];
        _statusItem.button.image = icon;

        NSMenu* menu = [[NSMenu alloc] init];

        addTrayItem(menu, @"Open PGP Manager", @selector(openApp:));

        _sepClip = [NSMenuItem separatorItem];
        [menu addItem:_sepClip];

        _itEncrypt = addTrayItem(menu, @"Encrypt Clipboard",         @selector(encryptClipboard:));
        _itSign    = addTrayItem(menu, @"Sign Clipboard",            @selector(signClipboard:));
        _itDecrypt = addTrayItem(menu, @"Decrypt Clipboard",         @selector(decryptClipboard:));
        _itVerify  = addTrayItem(menu, @"Verify Clipboard",          @selector(verifyClipboard:));
        _itImport  = addTrayItem(menu, @"Import Key from Clipboard", @selector(importClipboard:));

        _sepClip.hidden   = YES;
        _itEncrypt.hidden = YES;
        _itSign.hidden    = YES;
        _itDecrypt.hidden = YES;
        _itVerify.hidden  = YES;
        _itImport.hidden  = YES;

        [menu addItem:[NSMenuItem separatorItem]];
        addTrayItem(menu, @"Quit PGP Manager", @selector(quitApp:));

        _statusItem.menu = menu;
    });
}

// Kinds: 0 none, 1 text, 2 message, 3 signed, 4 key
void pgp_tray_set_clipboard(int kind) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (_itEncrypt == nil) return; // tray not set up yet
        _itEncrypt.hidden = (kind != 1);
        _itSign.hidden    = (kind != 1);
        _itDecrypt.hidden = (kind != 2);
        _itVerify.hidden  = (kind != 3);
        _itImport.hidden  = (kind != 4);
        _sepClip.hidden   = (kind == 0);
    });
}

void pgp_window_move_to_active_space(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        for (NSWindow* w in [NSApp windows]) {
            w.collectionBehavior |= NSWindowCollectionBehaviorMoveToActiveSpace;
        }
    });
}

// Wails forces NSApplicationActivationPolicyRegular at startup, which overrides
// LSUIElement in Info.plist.
void pgp_set_dock_icon_visible(int visible) {
    dispatch_async(dispatch_get_main_queue(), ^{
        NSApplicationActivationPolicy policy = visible
            ? NSApplicationActivationPolicyRegular
            : NSApplicationActivationPolicyAccessory;
        [NSApp setActivationPolicy:policy];
    });
}
