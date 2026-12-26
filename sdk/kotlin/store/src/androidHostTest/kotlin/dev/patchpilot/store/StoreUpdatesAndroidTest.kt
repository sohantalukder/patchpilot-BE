package dev.patchpilot.store

import android.content.ContextWrapper
import com.google.android.play.core.appupdate.testing.FakeAppUpdateManager
import com.google.android.play.core.install.model.AppUpdateType
import dev.patchpilot.data.StoreStatus
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull

/** check() combines PatchPilot's answer with Play's, using Play's FakeAppUpdateManager on the JVM. */
class StoreUpdatesAndroidTest {
    private val play = FakeAppUpdateManager(ContextWrapper(null))
    private var server = StoreStatus("update_available", "1.3.0", 2)
    private val updates = StoreUpdates({ server }, play)

    @Test
    fun offersAnUpdateOnlyWhenBothAgree() = runTest {
        play.setUpdateAvailable(130)
        play.setUpdatePriority(4)
        play.setClientVersionStalenessDays(3)
        assertEquals(StoreUpdate("1.3.0", 4, 3), updates.check())

        server = StoreStatus("up_to_date", "1.3.0", null)
        assertNull(updates.check(), "PatchPilot knows no newer release")

        server = StoreStatus("update_available", "1.3.0", 2)
        play.setUpdateNotAvailable()
        assertNull(updates.check(), "Play has not offered the staged release to this device yet")
    }

    /**
     * Play's flows need the PendingIntents the fake builds through android.jar, which are null off a device, so on the
     * JVM every flow reports "not allowed". This checks the flows never start without an update; the accepted path
     * needs a device (or Play's internal app sharing).
     */
    @Test
    fun flowsDoNotStartWithoutAnUpdate() = runTest {
        play.setUpdateNotAvailable()
        assertFalse(updates.startFlexible(NoLauncher()))
        assertFalse(updates.startImmediate(NoLauncher()))
        play.setUpdateAvailable(130, AppUpdateType.FLEXIBLE)
        assertFalse(updates.startImmediate(NoLauncher()))
    }
}
