package com.caveavin.app.data

import android.content.Context

class ServerPrefs(context: Context) {
    private val prefs = context.getSharedPreferences("cave_prefs", Context.MODE_PRIVATE)

    var baseUrl: String
        get() = prefs.getString(KEY_BASE_URL, DEFAULT_URL)?.trim()?.trimEnd('/') ?: DEFAULT_URL
        set(value) {
            prefs.edit().putString(KEY_BASE_URL, value.trim().trimEnd('/')).apply()
        }

    var showEmptyBottles: Boolean
        get() = prefs.getBoolean(KEY_SHOW_EMPTY, false)
        set(value) {
            prefs.edit().putBoolean(KEY_SHOW_EMPTY, value).apply()
        }

    companion object {
        private const val KEY_BASE_URL = "server_base_url"
        private const val KEY_SHOW_EMPTY = "show_empty_bottles"
        const val DEFAULT_URL = "http://192.168.1.100:8080"
    }
}
