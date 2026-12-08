//go:build darwin

#import <Cocoa/Cocoa.h>

int setAppActivationPolicy(int regular) {
	NSApplication *app = [NSApplication sharedApplication];
	if (app == nil) {
		return 0;
	}
	NSApplicationActivationPolicy target = regular
		? NSApplicationActivationPolicyRegular
		: NSApplicationActivationPolicyAccessory;
	if ([app activationPolicy] == target) {
		if (regular) {
			[app unhideWithoutActivation];
		}
		return 0;
	}
	[app setActivationPolicy:target];
	if (regular) {
		[app unhideWithoutActivation];
	}
	return 1;
}

void activateApp(void) {
	NSApplication *app = [NSApplication sharedApplication];
	if (app == nil) {
		return;
	}
	[app unhideWithoutActivation];
	[app activateIgnoringOtherApps:YES];
}
