// No public header: the module's umbrella must stay free of React's C++ headers so Swift can import it.
#import <RNPatchPilotSpec/RNPatchPilotSpec.h>

#if __has_include(<PatchPilotReactNative/PatchPilotReactNative-Swift.h>)
#import <PatchPilotReactNative/PatchPilotReactNative-Swift.h>
#else
#import "PatchPilotReactNative-Swift.h"
#endif

/// The PatchPilot TurboModule: updates (check, status, markHealthy, setTelemetryEnabled) and store prompts, forwarded to
/// the Swift PatchPilot class.
@interface RNPatchPilot : NSObject <NativePatchPilotSpec>
@end

@implementation RNPatchPilot

RCT_EXPORT_MODULE(PatchPilot)

- (void)check:(RCTPromiseResolveBlock)resolve reject:(RCTPromiseRejectBlock)reject
{
  [[PatchPilot shared] checkWithCompletion:^(NSDictionary<NSString *, id> *result) {
    resolve(result);
  }];
}

- (void)getStatus:(RCTPromiseResolveBlock)resolve reject:(RCTPromiseRejectBlock)reject
{
  resolve([[PatchPilot shared] status]);
}

- (void)markHealthy
{
  [[PatchPilot shared] markHealthy];
}

- (void)setTelemetryEnabled:(BOOL)enabled
{
  [[PatchPilot shared] setTelemetry:enabled];
}

- (void)checkStoreUpdate:(RCTPromiseResolveBlock)resolve reject:(RCTPromiseRejectBlock)reject
{
  [[PatchPilot shared] checkStoreWithCompletion:^(NSDictionary<NSString *, id> *update, NSString *error) {
    if (error != nil) {
      reject(@"store_check", error, nil);
    } else {
      resolve(update ?: (id)[NSNull null]);
    }
  }];
}

// iOS has no in-app update flow: the store page is the only path.
- (void)startStoreUpdate:(NSString *)type resolve:(RCTPromiseResolveBlock)resolve reject:(RCTPromiseRejectBlock)reject
{
  resolve(@NO);
}

- (void)completeStoreUpdate:(RCTPromiseResolveBlock)resolve reject:(RCTPromiseRejectBlock)reject
{
  resolve(nil);
}

- (void)openStore:(NSString *)appStoreId resolve:(RCTPromiseResolveBlock)resolve reject:(RCTPromiseRejectBlock)reject
{
  [[PatchPilot shared] openStoreWithAppStoreId:appStoreId completion:^(BOOL opened) {
    resolve(@(opened));
  }];
}

- (std::shared_ptr<facebook::react::TurboModule>)getTurboModule:(const facebook::react::ObjCTurboModule::InitParams &)params
{
  return std::make_shared<facebook::react::NativePatchPilotSpecJSI>(params);
}

@end
