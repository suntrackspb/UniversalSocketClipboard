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

char *promptAddress(const char *current) {
    __block char *result = NULL;
    onMain(^{
        [NSApp activateIgnoringOtherApps:YES];
        NSAlert *alert = [[NSAlert alloc] init];
        alert.messageText = @"Адрес сервера";
        alert.informativeText = @"Введите IP и порт сервера, например 192.168.1.1:9090.";
        NSTextField *field = [[NSTextField alloc] initWithFrame:NSMakeRect(0, 0, 320, 24)];
        field.stringValue = [NSString stringWithUTF8String:current];
        alert.accessoryView = field;
        [alert addButtonWithTitle:@"Сохранить"];
        [alert addButtonWithTitle:@"Отмена"];
        alert.window.initialFirstResponder = field;
        if ([alert runModal] == NSAlertFirstButtonReturn) result = strdup(field.stringValue.UTF8String);
        [field release];
        [alert release];
    });
    return result;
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

char *chooseProfile(void) {
    __block char *result = NULL;
    onMain(^{
        [NSApp activateIgnoringOtherApps:YES];
        NSOpenPanel *panel = [NSOpenPanel openPanel];
        panel.title = @"Открыть профиль устройства";
        panel.allowedFileTypes = @[@"clipprofile"];
        if ([panel runModal] == NSModalResponseOK) result = strdup(panel.URL.fileSystemRepresentation);
    });
    return result;
}
