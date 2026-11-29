package space.freeward.freeward

import android.Manifest
import android.annotation.SuppressLint
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.os.Build
import android.hardware.Sensor
import android.hardware.SensorEvent
import android.hardware.SensorEventListener
import android.hardware.SensorManager
import android.provider.Settings
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.EventChannel
import io.flutter.plugin.common.MethodChannel
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import dev.amirzr.flutter_v2ray_client.v2ray.core.V2rayCoreManager

class MainActivity : FlutterActivity() {
    private var notice: MethodChannel? = null
    private var nextServer: BroadcastReceiver? = null

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        val messenger = flutterEngine.dartExecutor.binaryMessenger

        // The connection notification: server, time, speed, and two buttons.
        // It takes the place of the VPN library's plain one (same id and
        // channel), so there is only ever one.
        notice = MethodChannel(messenger, "freeward/notify").apply {
            setMethodCallHandler { call, result ->
                if (call.method == "end") {
                    if (!running()) NotificationManagerCompat.from(this@MainActivity).cancel(NOTICE_ID)
                    result.success(null)
                } else if (call.method == "update") {
                    showNotice(
                        call.argument<String>("title") ?: "Freeward VPN",
                        call.argument<String>("text") ?: "",
                        call.argument<String>("stop") ?: "Disconnect",
                        call.argument<String>("next") ?: "Next server",
                    )
                    result.success(null)
                } else {
                    result.notImplemented()
                }
            }
        }
        nextServer = object : BroadcastReceiver() {
            override fun onReceive(context: Context, intent: Intent) {
                notice?.invokeMethod("next", null)
            }
        }
        ContextCompat.registerReceiver(
            this, nextServer, IntentFilter(NEXT_SERVER), ContextCompat.RECEIVER_NOT_EXPORTED,
        )

        // The phone's id for this app. Android keeps it through reinstalls
        // (it changes only after a factory reset), so the account stays.
        MethodChannel(messenger, "freeward/phone").setMethodCallHandler { call, result ->
            when (call.method) {
                "id" -> {
                    @SuppressLint("HardwareIds")
                    val id = Settings.Secure.getString(contentResolver, Settings.Secure.ANDROID_ID)
                    result.success(if (id.isNullOrEmpty()) null else "android:$id")
                }
                // The name the owner gave the phone, e.g. "Galaxy S23 Кати".
                "name" -> {
                    val named = Settings.Global.getString(contentResolver, "device_name")
                    result.success(if (named.isNullOrBlank()) android.os.Build.MODEL else named)
                }
                else -> result.notImplemented()
            }
        }

        // Which way is down, so the substance rolls like mercury.
        EventChannel(messenger, "freeward/tilt").setStreamHandler(object : EventChannel.StreamHandler {
            private var listener: SensorEventListener? = null

            override fun onListen(arguments: Any?, sink: EventChannel.EventSink) {
                val sensors = getSystemService(Context.SENSOR_SERVICE) as SensorManager
                val sensor = sensors.getDefaultSensor(Sensor.TYPE_GRAVITY)
                    ?: sensors.getDefaultSensor(Sensor.TYPE_ACCELEROMETER) ?: return
                listener = object : SensorEventListener {
                    override fun onSensorChanged(e: SensorEvent) {
                        // The sensor reports "up"; the drop falls the other way.
                        sink.success(listOf(-e.values[0] / 9.81, -e.values[1] / 9.81))
                    }
                    override fun onAccuracyChanged(s: Sensor?, accuracy: Int) {}
                }
                sensors.registerListener(listener, sensor, SensorManager.SENSOR_DELAY_UI)
            }

            override fun onCancel(arguments: Any?) {
                val sensors = getSystemService(Context.SENSOR_SERVICE) as SensorManager
                listener?.let { sensors.unregisterListener(it) }
                listener = null
            }
        })
    }

    override fun onDestroy() {
        nextServer?.let { unregisterReceiver(it) }
        nextServer = null
        super.onDestroy()
    }

    // Only while the VPN core runs: a late update must never bring back a
    // notification that nothing can take away.
    private fun running(): Boolean = try {
        V2rayCoreManager.getInstance().isV2rayCoreRunning()
    } catch (_: Exception) {
        false
    }

    private fun showNotice(title: String, text: String, stop: String, next: String) {
        if (!running()) return
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) return
        val flags = PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
        val open = PendingIntent.getActivity(
            this, 1, packageManager.getLaunchIntentForPackage(packageName), flags,
        )
        val stopTap = PendingIntent.getBroadcast(
            this, 2, Intent(this, StopReceiver::class.java), flags,
        )
        val nextTap = PendingIntent.getBroadcast(
            this, 3, Intent(NEXT_SERVER).setPackage(packageName), flags,
        )
        val built = NotificationCompat.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.ic_stat)
            .setContentTitle(title)
            .setContentText(text)
            .setContentIntent(open)
            .addAction(0, stop, stopTap)
            .addAction(0, next, nextTap)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setSilent(true)
            .setShowWhen(false)
            .setCategory(NotificationCompat.CATEGORY_SERVICE)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .build()
        try {
            NotificationManagerCompat.from(this).notify(NOTICE_ID, built)
        } catch (_: SecurityException) {
        }
    }

    companion object {
        // The VPN library's own notification id and channel.
        private const val NOTICE_ID = 1
        private const val CHANNEL = "A_FLUTTER_V2RAY_SERVICE_CH_ID"
        private const val NEXT_SERVER = "space.freeward.NEXT_SERVER"
    }
}
