package com.caveavin.app

import androidx.appcompat.app.AppCompatDelegate
import androidx.multidex.MultiDexApplication

class CaveApp : MultiDexApplication() {
    override fun onCreate() {
        super.onCreate()
        AppCompatDelegate.setCompatVectorFromResourcesEnabled(true)
    }
}
