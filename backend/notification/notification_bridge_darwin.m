#import <UserNotifications/UserNotifications.h>
#import <Foundation/Foundation.h>

@interface PGPNotifDelegate : NSObject <UNUserNotificationCenterDelegate>
@end

@implementation PGPNotifDelegate

- (void)userNotificationCenter:(UNUserNotificationCenter*)center
    willPresentNotification:(UNNotification*)notification
    withCompletionHandler:(void (^)(UNNotificationPresentationOptions))completionHandler
{
    completionHandler(UNNotificationPresentationOptionBanner | UNNotificationPresentationOptionSound);
}

@end

static PGPNotifDelegate* _delegate = nil;
static BOOL _notifAvailable = NO;
static BOOL _notifAuthorized = NO;

// UNUserNotificationCenter crashes without an app bundle (e.g. in wails dev).
static BOOL pgp_has_bundle(void) {
    NSString* bid = [[NSBundle mainBundle] bundleIdentifier];
    return (bid != nil && bid.length > 0);
}

void pgp_setup_notifications(void) {
    if (!pgp_has_bundle()) {
        return;
    }

    UNUserNotificationCenter* center = [UNUserNotificationCenter currentNotificationCenter];
    _delegate = [[PGPNotifDelegate alloc] init];
    [center setDelegate:_delegate];
    _notifAvailable = YES;
}

void pgp_request_permission(void) {
    if (!_notifAvailable) return;
    UNUserNotificationCenter* center = [UNUserNotificationCenter currentNotificationCenter];
    [center requestAuthorizationWithOptions:(UNAuthorizationOptionAlert | UNAuthorizationOptionSound)
                          completionHandler:^(BOOL granted, NSError* err) {
        (void)err;
        _notifAuthorized = granted;
    }];
    // The completion handler above only fires after the user answered the dialog,
    // so read a previously granted state here.
    [center getNotificationSettingsWithCompletionHandler:^(UNNotificationSettings* settings) {
        if (settings.authorizationStatus == UNAuthorizationStatusAuthorized ||
            settings.authorizationStatus == UNAuthorizationStatusProvisional) {
            _notifAuthorized = YES;
        }
    }];
}

int pgp_notifications_ready(void) {
    return (_notifAvailable && _notifAuthorized) ? 1 : 0;
}

void pgp_show_simple_notification(const char* notifID, const char* title, const char* body) {
    if (!_notifAvailable) return;

    UNMutableNotificationContent* content = [[UNMutableNotificationContent alloc] init];
    content.title = [NSString stringWithUTF8String:title];
    content.body  = [NSString stringWithUTF8String:body];
    content.sound = UNNotificationSound.defaultSound;

    UNNotificationRequest* req =
        [UNNotificationRequest requestWithIdentifier:[NSString stringWithUTF8String:notifID]
                                             content:content
                                             trigger:nil];
    [[UNUserNotificationCenter currentNotificationCenter]
        addNotificationRequest:req withCompletionHandler:nil];
}
