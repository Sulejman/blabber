#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>
#include <ApplicationServices/ApplicationServices.h>

// Forward declaration of Go callback
extern void goModifierCallback(int pressed);

// Check if accessibility is enabled
int checkAccessibility(void) {
    return AXIsProcessTrusted() ? 1 : 0;
}

// Request accessibility permission (shows system prompt)
int requestAccessibility(void) {
    NSDictionary *options = @{(__bridge NSString *)kAXTrustedCheckOptionPrompt: @YES};
    return AXIsProcessTrustedWithOptions((__bridge CFDictionaryRef)options) ? 1 : 0;
}

// Key codes
#define kVK_RightOption 0x3D  // 61

// Track modifier state
static int rightOptionPressed = 0;

static CFMachPortRef eventTap = NULL;
static CFRunLoopSourceRef runLoopSource = NULL;
static CFRunLoopRef eventRunLoop = NULL;

static CGEventRef eventCallback(CGEventTapProxy proxy, CGEventType type, CGEventRef event, void *refcon) {
    if (type == kCGEventFlagsChanged) {
        // Get the keycode that triggered this flags change
        CGKeyCode keycode = (CGKeyCode)CGEventGetIntegerValueField(event, kCGKeyboardEventKeycode);

        // Only care about Right Option key (keycode 61 / 0x3D)
        if (keycode != kVK_RightOption) {
            return event;
        }

        CGEventFlags flags = CGEventGetFlags(event);

        // Check if Option/Alt flag is set (means key is pressed)
        int optionPressed = (flags & kCGEventFlagMaskAlternate) != 0;

        // Also verify no other modifiers are held (cleaner activation)
        int cmd = (flags & kCGEventFlagMaskCommand) != 0;
        int shift = (flags & kCGEventFlagMaskShift) != 0;
        int ctrl = (flags & kCGEventFlagMaskControl) != 0;

        int newState = (optionPressed && !cmd && !shift && !ctrl) ? 1 : 0;

        if (newState != rightOptionPressed) {
            rightOptionPressed = newState;
            goModifierCallback(newState);
        }
    }
    return event;
}

int startEventTap(void) {
    CGEventMask eventMask = CGEventMaskBit(kCGEventFlagsChanged);

    eventTap = CGEventTapCreate(
        kCGSessionEventTap,
        kCGHeadInsertEventTap,
        kCGEventTapOptionListenOnly,
        eventMask,
        eventCallback,
        NULL
    );

    if (eventTap == NULL) {
        return -1;  // Failed - likely needs accessibility permission
    }

    runLoopSource = CFMachPortCreateRunLoopSource(kCFAllocatorDefault, eventTap, 0);
    eventRunLoop = CFRunLoopGetCurrent();
    CFRunLoopAddSource(eventRunLoop, runLoopSource, kCFRunLoopCommonModes);
    CGEventTapEnable(eventTap, true);

    return 0;
}

void runEventLoop(void) {
    CFRunLoopRun();
}

void stopEventTap(void) {
    if (eventTap != NULL) {
        CGEventTapEnable(eventTap, false);
        if (eventRunLoop != NULL) {
            CFRunLoopRemoveSource(eventRunLoop, runLoopSource, kCFRunLoopCommonModes);
        }
        CFRelease(runLoopSource);
        CFRelease(eventTap);
        eventTap = NULL;
        runLoopSource = NULL;
    }
    if (eventRunLoop != NULL) {
        CFRunLoopStop(eventRunLoop);
        eventRunLoop = NULL;
    }
}
