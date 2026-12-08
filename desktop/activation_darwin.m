//go:build darwin

#import <Cocoa/Cocoa.h>

void setAppActivationPolicy(int regular) {
	NSApplication *app = [NSApplication sharedApplication];
	if (app == nil) {
		return;
	}
	if (regular) {
		if ([app activationPolicy] != NSApplicationActivationPolicyRegular) {
			[app setActivationPolicy:NSApplicationActivationPolicyRegular];
		}
		[app unhideWithoutActivation];
		[app activateIgnoringOtherApps:YES];
		return;
	}
	if ([app activationPolicy] != NSApplicationActivationPolicyAccessory) {
		[app setActivationPolicy:NSApplicationActivationPolicyAccessory];
	}
}
