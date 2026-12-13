package com.photoslicer.mobile

import android.app.Application
import android.app.NotificationChannel
import android.app.NotificationManager
import android.os.Build

class PhotoSlicerApp : Application() {
    override fun onCreate() {
        super.onCreate()
        createJobChannel()
    }

    // The channel exists before a job can start, so starting the foreground
    // service never races the first notification.
    private fun createJobChannel() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
        val channel = NotificationChannel(
            JobService.CHANNEL_ID,
            getString(R.string.job_channel_name),
            NotificationManager.IMPORTANCE_LOW
        ).apply {
            description = getString(R.string.job_channel_description)
            setShowBadge(false)
        }
        getSystemService(NotificationManager::class.java).createNotificationChannel(channel)
    }
}
