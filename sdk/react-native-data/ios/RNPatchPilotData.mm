// No public header: the module's umbrella must stay free of React's C++ headers so Swift can import it.
#import <RNPatchPilotDataSpec/RNPatchPilotDataSpec.h>

#if __has_include(<PatchPilotReactNativeData/PatchPilotReactNativeData-Swift.h>)
#import <PatchPilotReactNativeData/PatchPilotReactNativeData-Swift.h>
#else
#import "PatchPilotReactNativeData-Swift.h"
#endif

/// The PatchPilotData TurboModule, forwarded to the Swift PatchPilotDataBridge.
@interface RNPatchPilotData : NativePatchPilotDataSpecBase <NativePatchPilotDataSpec>
@end

@implementation RNPatchPilotData

RCT_EXPORT_MODULE(PatchPilotData)

/// Configures the SDK on first use and starts the change events; returns the failure, or nil.
- (NSString *)start
{
  PatchPilotDataBridge *b = [PatchPilotDataBridge shared];
  NSString *failure = [b setUp];
  if (failure != nil) {
    return failure;
  }
  __weak RNPatchPilotData *weakSelf = self;
  [b watch:^(NSString *revisionId) {
    [weakSelf emitOnChange:@{@"revisionId" : revisionId ?: [NSNull null]}];
  }];
  return nil;
}

/// Resolves with body's answer (nil becomes null), or rejects when the SDK can't start.
- (void)answer:(RCTPromiseResolveBlock)resolve reject:(RCTPromiseRejectBlock)reject body:(id (^)(PatchPilotDataBridge *b))body
{
  NSString *failure = [self start];
  if (failure != nil) {
    reject(@"patchpilot_data", failure, nil);
    return;
  }
  resolve(body([PatchPilotDataBridge shared]) ?: [NSNull null]);
}

- (void)getBool:(NSString *)key resolve:(RCTPromiseResolveBlock)resolve reject:(RCTPromiseRejectBlock)reject
{
  [self answer:resolve reject:reject body:^id(PatchPilotDataBridge *b) { return [b getBool:key]; }];
}

- (void)getInt:(NSString *)key resolve:(RCTPromiseResolveBlock)resolve reject:(RCTPromiseRejectBlock)reject
{
  [self answer:resolve reject:reject body:^id(PatchPilotDataBridge *b) { return [b getInt:key]; }];
}

- (void)getDouble:(NSString *)key resolve:(RCTPromiseResolveBlock)resolve reject:(RCTPromiseRejectBlock)reject
{
  [self answer:resolve reject:reject body:^id(PatchPilotDataBridge *b) { return [b getDouble:key]; }];
}

- (void)getString:(NSString *)key resolve:(RCTPromiseResolveBlock)resolve reject:(RCTPromiseRejectBlock)reject
{
  [self answer:resolve reject:reject body:^id(PatchPilotDataBridge *b) { return [b getString:key]; }];
}

- (void)getJson:(NSString *)key resolve:(RCTPromiseResolveBlock)resolve reject:(RCTPromiseRejectBlock)reject
{
  [self answer:resolve reject:reject body:^id(PatchPilotDataBridge *b) { return [b getJson:key]; }];
}

- (void)flag:(NSString *)key
    attributes:(NSDictionary *)attributes
       resolve:(RCTPromiseResolveBlock)resolve
        reject:(RCTPromiseRejectBlock)reject
{
  [self answer:resolve reject:reject body:^id(PatchPilotDataBridge *b) { return [b flag:key attributes:attributes]; }];
}

- (void)resource:(NSString *)path resolve:(RCTPromiseResolveBlock)resolve reject:(RCTPromiseRejectBlock)reject
{
  [self answer:resolve reject:reject body:^id(PatchPilotDataBridge *b) { return [b resource:path]; }];
}

- (void)revisionId:(RCTPromiseResolveBlock)resolve reject:(RCTPromiseRejectBlock)reject
{
  [self answer:resolve reject:reject body:^id(PatchPilotDataBridge *b) { return [b revisionId]; }];
}

- (void)refresh:(RCTPromiseResolveBlock)resolve reject:(RCTPromiseRejectBlock)reject
{
  NSString *failure = [self start];
  if (failure != nil) {
    reject(@"patchpilot_data", failure, nil);
    return;
  }
  [[PatchPilotDataBridge shared] refreshWithCompletion:^(NSDictionary<NSString *, id> *result) {
    resolve(result);
  }];
}

- (void)invalidate
{
  [[PatchPilotDataBridge shared] stopWatching];
}

- (std::shared_ptr<facebook::react::TurboModule>)getTurboModule:(const facebook::react::ObjCTurboModule::InitParams &)params
{
  return std::make_shared<facebook::react::NativePatchPilotDataSpecJSI>(params);
}

@end
