package dev.patchpilot.store

import dev.patchpilot.data.StoreStatus
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import platform.UIKit.UIViewController

/** check() maps PatchPilot's answer; openStore() needs the embedded appStoreId. The HTTP side is tested in patchpilot-data. */
class StoreUpdatesIosTest {
    @Test
    fun checkMapsTheAnswer() = runTest {
        assertEquals(StoreUpdate("1.3.0", null, null), StoreUpdates({ StoreStatus("update_available", "1.3.0", null) }, "1").check())
        assertNull(StoreUpdates({ StoreStatus("up_to_date", "1.3.0", null) }, "1").check())
        assertNull(StoreUpdates({ StoreStatus("unknown", null, null) }, "1").check())
    }

    @Test
    fun openStoreNeedsAnAppStoreId() {
        assertFalse(StoreUpdates({ StoreStatus("unknown", null, null) }, null).openStore(UIViewController()))
    }
}
