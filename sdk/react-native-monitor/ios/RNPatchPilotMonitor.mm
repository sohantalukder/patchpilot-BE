// No public header: the module's umbrella must stay free of React's C++ headers so Swift can import it.
#import <RNPatchPilotMonitorSpec/RNPatchPilotMonitorSpec.h>

#if __has_include(<PatchPilotReactNativeMonitor/PatchPilotReactNativeMonitor-Swift.h>)
#import <PatchPilotReactNativeMonitor/PatchPilotReactNativeMonitor-Swift.h>
#else
#import "PatchPilotReactNativeMonitor-Swift.h"
#endif

/// The PatchPilotMonitor TurboModule, forwarded to the Swift PatchPilotMonitorBridge.
@interface RNPatchPilotMonitor : NativePatchPilotMonitorSpecBase <NativePatchPilotMonitorSpec>
@end

@implementation RNPatchPilotMonitor

RCT_EXPORT_MODULE(PatchPilotMonitor)

/// The core's start is main-actor bound; one serial queue also keeps every call after start in order.
- (dispatch_queue_t)methodQueue
{
  return dispatch_get_main_queue();
}

- (void)start:(BOOL)sendDebug
              sdkVersion:(NSString *)sdkVersion
    accessibilityContext:(BOOL)accessibilityContext
            integrations:(NSArray *)integrations
                 runtime:(NSDictionary *)runtime
                 resolve:(RCTPromiseResolveBlock)resolve
                  reject:(RCTPromiseRejectBlock)reject
{
  [PatchPilotMonitorBridge startWithSendDebug:sendDebug
                                   sdkVersion:sdkVersion
                         accessibilityContext:accessibilityContext
                                 integrations:integrations
                                      runtime:runtime
                                         done:^(BOOL active) { resolve(@(active)); }];
}

- (void)setConsent:(NSString *)consent
{
  [PatchPilotMonitorBridge setConsent:consent];
}

- (void)log:(NSString *)severity body:(NSString *)body attributes:(NSDictionary *)attributes
{
  [PatchPilotMonitorBridge log:severity body:body attributes:attributes];
}

- (void)addStep:(NSString *)body
{
  [PatchPilotMonitorBridge addStep:body];
}

- (void)addScreen:(NSString *)name
{
  [PatchPilotMonitorBridge addScreen:name];
}

/// Synchronous, on the JavaScript thread rather than methodQueue, so a fatal error is on disk before JavaScript goes on.
- (NSNumber *)captureException:(NSArray *)exceptions
                       handled:(BOOL)handled
                     mechanism:(NSString *)mechanism
                      rawTrace:(NSString *)rawTrace
                         fatal:(BOOL)fatal
{
  [PatchPilotMonitorBridge captureException:exceptions handled:handled mechanism:mechanism rawTrace:rawTrace fatal:fatal];
  return @YES;
}

- (void)setUser:(NSString *)id
{
  [PatchPilotMonitorBridge setUser:id];
}

- (void)sendTestError
{
  [PatchPilotMonitorBridge sendTestError];
}

- (void)flush
{
  [PatchPilotMonitorBridge flush];
}

- (void)deleteData
{
  [PatchPilotMonitorBridge deleteData];
}

- (void)setCapture:(BOOL)on
{
  [PatchPilotMonitorBridge setCapture:on];
}

- (std::shared_ptr<facebook::react::TurboModule>)getTurboModule:(const facebook::react::ObjCTurboModule::InitParams &)params
{
  return std::make_shared<facebook::react::NativePatchPilotMonitorSpecJSI>(params);
}

@end
