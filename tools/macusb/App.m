#import <Cocoa/Cocoa.h>
#import <ServiceManagement/ServiceManagement.h>
#import <IOKit/IOKitLib.h>
#import <CoreServices/CoreServices.h>

// Only the menu bar app can start the browser. The child sends state
// transitions, never user content or instructions to open arbitrary URLs.
@interface Companion : NSObject <NSApplicationDelegate, NSMenuDelegate>
@property(strong) NSStatusItem *status;
@property(strong) NSMenuItem *info, *login, *automatic;
@property(strong) NSTask *task;
@property(strong) NSPipe *lifetime;
@property(strong) NSURL *address;
@property BOOL quitting, silent, requested, notified;
@property NSTimeInterval lastOpen;
@property IONotificationPortRef port;
@property io_iterator_t added, removed;
@end

static void devicesChanged(void *context, io_iterator_t entries) {
    io_object_t item;
    BOOL changed = NO;
    while ((item = IOIteratorNext(entries))) { IOObjectRelease(item); changed = YES; }
    if (changed) [(__bridge Companion *)context performSelector:@selector(didChange:) withObject:nil];
}

@implementation Companion
- (void)showStatus:(NSString *)value {
    self.info.title = value;
    self.status.button.toolTip = [@"SongFrog USB · " stringByAppendingString:value];
}

- (void)refreshDevices {
    if (self.quitting || !self.task.running) return;
    NSError *error = nil;
    [self.lifetime.fileHandleForWriting writeData:[@"devices\n" dataUsingEncoding:NSUTF8StringEncoding] error:&error];
}

- (void)didChange:(NSNotification *)note {
    [NSObject cancelPreviousPerformRequestsWithTarget:self selector:@selector(refreshDevices) object:nil];
    [self performSelector:@selector(refreshDevices) withObject:nil afterDelay:0.22];
}

- (void)watchDevices {
    NSNotificationCenter *center = NSWorkspace.sharedWorkspace.notificationCenter;
    for (NSString *name in @[NSWorkspaceDidMountNotification, NSWorkspaceDidUnmountNotification, NSWorkspaceDidWakeNotification]) {
        [center addObserver:self selector:@selector(didChange:) name:name object:nil];
    }
    self.port = IONotificationPortCreate(kIOMainPortDefault);
    if (!self.port) return;
    IONotificationPortSetDispatchQueue(self.port, dispatch_get_main_queue());
    void *owner = (__bridge void *)self;
    if (IOServiceAddMatchingNotification(self.port,kIOFirstMatchNotification,IOServiceMatching("IOUSBHostInterface"),
                                       devicesChanged,owner,&_added)==KERN_SUCCESS) devicesChanged(owner,_added);
    if (IOServiceAddMatchingNotification(self.port,kIOTerminatedNotification,IOServiceMatching("IOUSBHostInterface"),
                                       devicesChanged,owner,&_removed)==KERN_SUCCESS) devicesChanged(owner,_removed);
}

- (void)menuNeedsUpdate:(NSMenu *)menu {
    SMAppServiceStatus status = SMAppService.mainAppService.status;
    self.login.state = status==SMAppServiceStatusEnabled ? NSControlStateValueOn : NSControlStateValueOff;
    self.login.title = status==SMAppServiceStatusRequiresApproval ? @"Allow in Login Items…" : @"Open at Login";
    self.automatic.state = [NSUserDefaults.standardUserDefaults boolForKey:@"ManualOpen"] ? NSControlStateValueOff : NSControlStateValueOn;
}

- (void)toggleAutomatic:(id)sender {
    NSUserDefaults *prefs = NSUserDefaults.standardUserDefaults;
    [prefs setBool:![prefs boolForKey:@"ManualOpen"] forKey:@"ManualOpen"];
}

- (void)toggleLogin:(id)sender {
    SMAppService *service = SMAppService.mainAppService;
    if (service.status == SMAppServiceStatusRequiresApproval) {
        [SMAppService openSystemSettingsLoginItems];
        return;
    }
    NSError *error = nil;
    BOOL ok = service.status==SMAppServiceStatusEnabled ? [service unregisterAndReturnError:&error] : [service registerAndReturnError:&error];
    if (!ok || service.status == SMAppServiceStatusRequiresApproval) {
        NSAlert *alert = [NSAlert new];
        alert.messageText = @"Check Login Items";
        alert.informativeText = @"Manage SongFrog USB in System Settings. You can still open the app yourself.";
        [alert addButtonWithTitle:@"Open Settings"];
        [alert addButtonWithTitle:@"Cancel"];
        if ([alert runModal] == NSAlertFirstButtonReturn) [SMAppService openSystemSettingsLoginItems];
    }
}

- (void)openTab:(BOOL)manual {
    if (!self.address) { self.requested |= manual; return; }
    NSTimeInterval now = NSProcessInfo.processInfo.systemUptime;
    if (self.lastOpen && now - self.lastOpen < (manual ? 1.0 : 2.0)) return;
    self.lastOpen = now;
    NSWorkspaceOpenConfiguration *options = NSWorkspaceOpenConfiguration.configuration;
    options.activates = manual;
    [NSWorkspace.sharedWorkspace openURL:self.address configuration:options completionHandler:^(NSRunningApplication *app, NSError *error) {
        if (error) dispatch_async(dispatch_get_main_queue(), ^{
            self.lastOpen = 0;
            [self showStatus:@"Couldn’t open the browser"];
        });
    }];
}

- (void)openLibrary:(id)sender {
    if (!self.task.running && !self.quitting) [self startBridge];
    [self refreshDevices];
    [self openTab:YES];
}

- (BOOL)applicationShouldHandleReopen:(NSApplication *)app hasVisibleWindows:(BOOL)visible {
    [self openLibrary:nil];
    return NO;
}

- (void)application:(NSApplication *)app openURLs:(NSArray<NSURL *> *)urls {
    for (NSURL *url in urls) {
        if ([url.absoluteString isEqualToString:@"songfrog-usb://open"]) {
            if (self.status) [self openLibrary:nil]; else self.requested = YES;
            break;
        }
    }
}

- (void)receiveLine:(NSString *)line {
    if (self.quitting) return;
    if (!self.address) {
        NSURL *url = [NSURL URLWithString:line];
        if (![url.scheme isEqual:@"http"] || ![url.host isEqual:@"127.0.0.1"] || !url.port || url.user ||
            url.password || url.query || url.fragment || [url.path rangeOfString:@"^/[a-z2-7]{13}/?$" options:NSRegularExpressionSearch].location==NSNotFound) {
            [self showStatus:@"Couldn’t start SongFrog USB"];
            return;
        }
        self.address = url;
        if (!self.silent || self.requested) [self openTab:YES];
        self.requested = NO;
        self.silent = YES;
        return;
    }
    NSArray *fields = [line componentsSeparatedByString:@" "];
    if (fields.count != 4 || ![fields[0] isEqual:@"STATE"]) return;
    NSString *state = fields[1], *mode = fields[2];
    NSDictionary *labels = @{
        @"waiting": @"Waiting for HiBy", @"lost": @"HiBy disconnected", @"closed": @"HiBy disconnected",
        @"ready": [mode isEqual:@"adb"] ? @"Connected via ADB" : @"Connected via USB Storage",
        @"scanning": @"Opening your library…", @"busy": @"SongFrog is open on HiBy",
        @"handoff": @"Switching to USB…", @"settling": @"Waiting for HiBy…",
        @"closing": @"Disconnecting…", @"card": @"Card unavailable",
        @"mount": @"Waiting for USB Storage", @"other": @"Waiting for HiBy",
        @"permission": @"Allow card access", @"debug": @"Waiting for USB access",
        @"sdk": @"Can’t find ADB", @"multiple": @"Two libraries found"
    };
    [self showStatus:labels[state] ?: @"Check your HiBy"];
    if ([@[@"waiting",@"lost",@"closed",@"other"] containsObject:state]) { self.notified = NO; return; }
    // A valid card, or a CompásOS player reporting a conflict. Connecting
    // a phone or an unrelated drive must never launch a browser.
    BOOL recognized = [@[@"scanning",@"ready",@"busy",@"handoff",@"card",@"memory"] containsObject:state];
    if (!recognized || self.notified) return;
    self.notified = YES;
    if ([fields[3] isEqual:@"true"] || [NSUserDefaults.standardUserDefaults boolForKey:@"ManualOpen"]) return;
    [self openTab:NO];
}

- (void)startBridge {
    self.address = nil;
    self.notified = NO;
    [self showStatus:@"Waiting for HiBy"];
    NSTask *task = [NSTask new];
    self.task = task;
    task.executableURL = [[NSBundle.mainBundle.executableURL URLByDeletingLastPathComponent] URLByAppendingPathComponent:@"bridge"];
    task.arguments = @[@"-app"];
    NSPipe *output = [NSPipe pipe];
    self.lifetime = [NSPipe pipe];
    task.standardInput = self.lifetime;
    task.standardOutput = output;
    task.standardError = NSFileHandle.fileHandleWithNullDevice;
    __weak Companion *owner = self;
    task.terminationHandler = ^(NSTask *ended) {
        dispatch_async(dispatch_get_main_queue(), ^{
            if (owner.quitting || owner.task != ended) return;
            owner.address = nil;
            [owner showStatus:@"SongFrog USB stopped. Open it again."];
        });
    };
    NSError *err = nil;
    if (![task launchAndReturnError:&err]) { [self showStatus:@"Couldn’t start SongFrog USB"]; return; }
    dispatch_async(dispatch_get_global_queue(QOS_CLASS_UTILITY,0), ^{
        // A single read can contain multiple lines, or part of a URL.
        char line[512];
        FILE *file = fdopen(dup(output.fileHandleForReading.fileDescriptor),"r");
        if (!file) return;
        while (fgets(line,sizeof(line),file)) {
            @autoreleasepool {
                NSString *value = [[NSString stringWithUTF8String:line] stringByTrimmingCharactersInSet:NSCharacterSet.newlineCharacterSet];
                dispatch_async(dispatch_get_main_queue(), ^{
                    if (owner.task == task) [owner receiveLine:value];
                });
            }
        }
        fclose(file);
    });
}

- (void)applicationDidFinishLaunching:(NSNotification *)note {
    NSAppleEventDescriptor *event = NSAppleEventManager.sharedAppleEventManager.currentAppleEvent;
    NSAppleEventDescriptor *source = [event paramDescriptorForKeyword:keyAEPropData];
    self.silent = self.silent || [event paramDescriptorForKeyword:keyAELaunchedAsLogInItem]!=nil ||
        source.enumCodeValue==keyAELaunchedAsLogInItem || source.typeCodeValue==keyAELaunchedAsLogInItem;
    self.status = [NSStatusBar.systemStatusBar statusItemWithLength:NSVariableStatusItemLength];
    NSImage *icon = [NSBundle.mainBundle imageForResource:@"frog"];
    icon.size = NSMakeSize(21,21);
    self.status.button.image = icon;
    self.status.button.accessibilityLabel = @"SongFrog USB";
    NSMenu *menu = [NSMenu new];
    menu.delegate = self;
    self.info = [menu addItemWithTitle:@"Waiting for HiBy" action:NULL keyEquivalent:@""];
    [menu addItem:NSMenuItem.separatorItem];
    NSMenuItem *open = [menu addItemWithTitle:@"Open SongFrog in Browser" action:@selector(openLibrary:) keyEquivalent:@""];
    open.target = self;
    self.automatic = [menu addItemWithTitle:@"Open Library When HiBy Connects" action:@selector(toggleAutomatic:) keyEquivalent:@""];
    self.automatic.target = self;
    self.login = [menu addItemWithTitle:@"Open at Login" action:@selector(toggleLogin:) keyEquivalent:@""];
    self.login.target = self;
    [menu addItem:NSMenuItem.separatorItem];
    [menu addItemWithTitle:@"Quit SongFrog USB" action:@selector(terminate:) keyEquivalent:@"q"];
    self.status.menu = menu;
    [self watchDevices];
    [self startBridge];
}

- (void)applicationWillTerminate:(NSNotification *)note {
    self.quitting = YES;
    [NSObject cancelPreviousPerformRequestsWithTarget:self];
    [NSWorkspace.sharedWorkspace.notificationCenter removeObserver:self];
    if (self.added) IOObjectRelease(self.added);
    if (self.removed) IOObjectRelease(self.removed);
    if (self.port) IONotificationPortDestroy(self.port);
    self.task.terminationHandler = nil;
    [self.lifetime.fileHandleForWriting closeFile];
    if (self.task.running) [self.task waitUntilExit];
}
@end

int main(int argc, const char *argv[]) {
    @autoreleasepool {
        if (argc == 2 && (strcmp(argv[1],"--login-status")==0 || strcmp(argv[1],"--enable-login")==0)) {
            SMAppService *service = SMAppService.mainAppService;
            SMAppServiceStatus status = service.status;
            if (strcmp(argv[1],"--enable-login")==0 &&
                (status==SMAppServiceStatusNotRegistered || status==SMAppServiceStatusNotFound)) {
                NSError *error = nil;
                if (![service registerAndReturnError:&error])
                    fprintf(stderr,"Login item (%ld): %s\n",(long)error.code,error.localizedDescription.UTF8String);
            }
            printf("Login status: %ld\n",(long)service.status);
            return service.status==SMAppServiceStatusEnabled ? 0 : 1;
        }
        NSApplication *app = NSApplication.sharedApplication;
        __attribute__((objc_precise_lifetime)) Companion *delegate = [Companion new];
        delegate.silent = argc==2 && strcmp(argv[1],"--background")==0;
        app.delegate = delegate;
        [app run];
    }
    return 0;
}
