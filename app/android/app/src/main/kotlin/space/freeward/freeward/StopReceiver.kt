package space.freeward.freeward

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import dev.amirzr.flutter_v2ray_client.v2ray.services.V2rayVPNService
import dev.amirzr.flutter_v2ray_client.v2ray.utils.AppConfigs

/// «Disconnect» in the notification. It notes that the person switched the
/// VPN off on purpose (so the app does not reconnect by itself) and stops
/// the VPN service. It works even when the app itself is closed.
class StopReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        // The same store Flutter's shared_preferences reads, under its prefix.
        context.getSharedPreferences("FlutterSharedPreferences", Context.MODE_PRIVATE)
            .edit().putBoolean("flutter.user_stopped", true).commit()
        val stop = Intent(context, V2rayVPNService::class.java)
            .putExtra("COMMAND", AppConfigs.V2RAY_SERVICE_COMMANDS.STOP_SERVICE)
        context.startService(stop)
    }
}
