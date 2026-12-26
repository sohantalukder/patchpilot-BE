package dev.patchpilot.store

import dev.patchpilot.data.PatchPilotData
import dev.patchpilot.data.StoreStatus
import platform.Foundation.NSNumber
import platform.Foundation.NSURL
import platform.StoreKit.SKStoreProductParameterITunesItemIdentifier
import platform.StoreKit.SKStoreProductViewController
import platform.StoreKit.SKStoreProductViewControllerDelegateProtocol
import platform.UIKit.UIApplication
import platform.UIKit.UIViewController
import platform.darwin.NSObject

/**
 * Store update prompts on iOS. Apple has no "latest version" API, so [check] asks PatchPilot, and [openStore] shows the
 * app's own App Store page, named by `appStoreId` in PatchPilotData.embedded.json (never by the server's answer).
 */
public actual class StoreUpdates internal constructor(
    private val status: suspend () -> StoreStatus,
    private val appStoreId: String?,
) {
    public constructor(data: PatchPilotData) : this(data::storeStatus, data.appStoreId)

    private val dismiss = Dismiss()

    public actual suspend fun check(): StoreUpdate? = status().update()

    /**
     * Presents the App Store page over [from] (falling back to the App Store app if the page can't load). Call on the
     * main thread. False when the embedded file has no `appStoreId`.
     */
    public fun openStore(from: UIViewController): Boolean {
        val id = appStoreId?.toLongOrNull() ?: return false
        val store = SKStoreProductViewController()
        store.delegate = dismiss
        store.loadProductWithParameters(mapOf(SKStoreProductParameterITunesItemIdentifier to NSNumber(longLong = id))) { loaded, _ ->
            if (!loaded) {
                store.dismissViewControllerAnimated(true, null)
                NSURL.URLWithString("itms-apps://apps.apple.com/app/id$id")?.let {
                    UIApplication.sharedApplication.openURL(it, emptyMap<Any?, Any>(), null)
                }
            }
        }
        from.presentViewController(store, animated = true, completion = null)
        return true
    }

    private class Dismiss : NSObject(), SKStoreProductViewControllerDelegateProtocol {
        override fun productViewControllerDidFinish(viewController: SKStoreProductViewController) {
            viewController.dismissViewControllerAnimated(true, null)
        }
    }
}
