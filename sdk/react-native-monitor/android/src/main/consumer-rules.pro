# BundleCode reads the OTA SDK's launched update through reflection.
-keep class dev.patchpilot.rn.PatchPilot { public static *** launchedUpdate(); }
