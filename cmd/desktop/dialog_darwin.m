#import <Cocoa/Cocoa.h>
#import <objc/runtime.h>
#import <string.h>

extern void desktopReopen(void);

static BOOL reopen(id self, SEL selector, NSApplication *app, BOOL visible) {
    desktopReopen();
    return YES;
}

void enableReopen(void) {
    Class delegate = NSClassFromString(@"AppDelegate");
    class_addMethod(delegate, @selector(applicationShouldHandleReopen:hasVisibleWindows:),
                    (IMP)reopen, "c@:@c");
}

static void onMain(dispatch_block_t block) {
    if ([NSThread isMainThread]) block();
    else dispatch_sync(dispatch_get_main_queue(), block);
}

void alertError(const char *text) {
    onMain(^{
        [NSApplication sharedApplication];
        [NSApp activateIgnoringOtherApps:YES];
        NSAlert *alert = [[NSAlert alloc] init];
        alert.messageText = @"OpenWRT Clipboard";
        alert.informativeText = [NSString stringWithUTF8String:text];
        [alert runModal];
        [alert release];
    });
}

extern void desktopSettingsAction(const char *, const char *);

@interface ClipboardSettings : NSObject {
@public
    NSWindow *window;
    NSTextField *address, *invite, *status, *profile, *last, *notice;
    NSButton *save, *pair, *openFile, *pause, *login;
    NSString *savedAddress;
    int revision;
}
@end

// The tray application has no Edit menu of its own.
@interface SettingsWindow : NSWindow
@end
@implementation SettingsWindow
- (BOOL)performKeyEquivalent:(NSEvent *)event {
    if ((event.modifierFlags & NSEventModifierFlagDeviceIndependentFlagsMask) == NSEventModifierFlagCommand) {
        NSDictionary *items = @{@"v": @"paste:", @"c": @"copy:", @"x": @"cut:", @"a": @"selectAll:", @"z": @"undo:"};
        NSString *selector = items[event.charactersIgnoringModifiers.lowercaseString];
        if (selector && [NSApp sendAction:NSSelectorFromString(selector) to:nil from:self]) return YES;
    }
    return [super performKeyEquivalent:event];
}
@end

@implementation ClipboardSettings
- (NSTextField *)label:(NSString *)text top:(CGFloat)top height:(CGFloat)height bold:(BOOL)bold {
    NSTextField *field = [NSTextField wrappingLabelWithString:text];
    field.frame = NSMakeRect(24, 450-top-height, 504, height);
    field.font = bold ? [NSFont boldSystemFontOfSize:15] : [NSFont systemFontOfSize:13];
    [window.contentView addSubview:field];
    return field;
}
- (NSTextField *)field:(NSString *)placeholder top:(CGFloat)top secret:(BOOL)secret {
    NSRect rect = NSMakeRect(24, 450-top-25, 340, 25);
    NSTextField *field = secret ? [[[NSSecureTextField alloc] initWithFrame:rect] autorelease]
                                : [[[NSTextField alloc] initWithFrame:rect] autorelease];
    field.placeholderString = placeholder;
    [window.contentView addSubview:field];
    return field;
}
- (NSButton *)button:(NSString *)title x:(CGFloat)x top:(CGFloat)top width:(CGFloat)width handler:(SEL)selector {
    NSButton *btn = [NSButton buttonWithTitle:title target:self action:selector];
    btn.frame = NSMakeRect(x, 450-top-30, width, 30);
    [window.contentView addSubview:btn];
    return btn;
}
- (id)init {
    if (!(self = [super init])) return nil;
    window = [[SettingsWindow alloc] initWithContentRect:NSMakeRect(0,0,552,450)
        styleMask:NSWindowStyleMaskTitled|NSWindowStyleMaskClosable|NSWindowStyleMaskMiniaturizable
        backing:NSBackingStoreBuffered defer:NO];
    window.title = @"OpenWRT Clipboard — Настройки";
    window.releasedWhenClosed = NO;
    status = [self label:@"" top:19 height:38 bold:YES];
    last = [self label:@"" top:55 height:20 bold:NO];
    pause = [self button:@"Приостановить" x:368 top:50 width:164 handler:@selector(togglePause:)];
    [self label:@"Привязка устройства" top:101 height:22 bold:YES];
    invite = [self field:@"Одноразовое приглашение с сервера" top:132 secret:YES];
    pair = [self button:@"Привязать" x:368 top:129 width:164 handler:@selector(redeem:)];
    profile = [self label:@"" top:176 height:22 bold:NO];
    openFile = [self button:@"Импорт профиля…" x:368 top:169 width:164 handler:@selector(importFile:)];
    [self label:@"Адрес сервера" top:229 height:22 bold:YES];
    address = [self field:@"192.168.1.1:9090" top:258 secret:NO];
    save = [self button:@"Сохранить" x:368 top:255 width:164 handler:@selector(save:)];
    login = [NSButton checkboxWithTitle:@"Запускать при входе в систему" target:self action:@selector(toggleLogin:)];
    login.frame = NSMakeRect(24, 116, 380, 24);
    [window.contentView addSubview:login];
    notice = [self label:@"" top:353 height:84 bold:NO];
    window.initialFirstResponder = invite;
    [window center];
    return self;
}
- (void)redeem:(id)sender { desktopSettingsAction("pair",invite.stringValue.UTF8String); }
- (void)save:(id)sender { desktopSettingsAction("address",address.stringValue.UTF8String); }
- (void)togglePause:(id)sender { desktopSettingsAction("pause",""); }
- (void)toggleLogin:(id)sender {
    login.state = login.state == NSControlStateValueOn ? NSControlStateValueOff : NSControlStateValueOn;
    desktopSettingsAction("login","");
}
- (void)importFile:(id)sender {
    NSOpenPanel *panel = [NSOpenPanel openPanel];
    panel.allowedFileTypes = @[@"clipprofile"];
    [panel beginSheetModalForWindow:window completionHandler:^(NSModalResponse response) {
        if (response == NSModalResponseOK) desktopSettingsAction("import",panel.URL.fileSystemRepresentation);
    }];
}
@end

static ClipboardSettings *settings;
void settingsCreate(void) { onMain(^{ settings = [[ClipboardSettings alloc] init]; }); }
void settingsShow(void) {
    onMain(^{
        [NSApp activateIgnoringOtherApps:YES];
        [settings->window deminiaturize:nil];
        [settings->window makeKeyAndOrderFront:nil];
    });
}
void settingsUpdate(const char *addr, const char *status, const char *profile, const char *last,
                    const char *notice, int flags, int revision) {
    onMain(^{
        NSString *address = [NSString stringWithUTF8String:addr];
        if (![address isEqualToString:settings->savedAddress] || revision != settings->revision) {
            [settings->savedAddress release];
            settings->savedAddress = [address copy];
            settings->address.stringValue = address;
        }
        if (revision != settings->revision) settings->invite.stringValue = @"";
        settings->revision = revision;
        settings->status.stringValue = [NSString stringWithUTF8String:status];
        settings->profile.stringValue = [NSString stringWithUTF8String:profile];
        settings->last.stringValue = [NSString stringWithUTF8String:last];
        settings->notice.stringValue = [NSString stringWithUTF8String:notice];
        settings->pause.enabled = (flags & 1) && !(flags & 8);
        settings->pause.title = flags & 2 ? @"Продолжить" : @"Приостановить";
        settings->login.state = flags & 4 ? NSControlStateValueOn : NSControlStateValueOff;
        settings->save.enabled = settings->pair.enabled = settings->openFile.enabled = !(flags & 8);
        settings->address.enabled = settings->invite.enabled = !(flags & 8);
    });
}
