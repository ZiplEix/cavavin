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

    var authToken: String
        get() = prefs.getString(KEY_AUTH_TOKEN, "").orEmpty()
        set(value) {
            prefs.edit().putString(KEY_AUTH_TOKEN, value).apply()
        }

    var username: String
        get() = prefs.getString(KEY_USERNAME, "").orEmpty()
        set(value) {
            prefs.edit().putString(KEY_USERNAME, value).apply()
        }

    var displayName: String
        get() = prefs.getString(KEY_DISPLAY_NAME, "").orEmpty()
        set(value) {
            prefs.edit().putString(KEY_DISPLAY_NAME, value).apply()
        }

    var role: String
        get() = prefs.getString(KEY_ROLE, "user").orEmpty()
        set(value) {
            prefs.edit().putString(KEY_ROLE, value).apply()
        }

    val isLoggedIn: Boolean
        get() = authToken.isNotBlank()

    fun saveLogin(result: LoginResult) {
        prefs.edit()
            .putString(KEY_AUTH_TOKEN, result.token)
            .putString(KEY_USERNAME, result.user.username)
            .putString(KEY_DISPLAY_NAME, result.user.displayName)
            .putString(KEY_ROLE, result.user.role)
            .apply()
    }

    fun clearAuth() {
        prefs.edit()
            .remove(KEY_AUTH_TOKEN)
            .remove(KEY_USERNAME)
            .remove(KEY_DISPLAY_NAME)
            .remove(KEY_ROLE)
            .apply()
    }

    companion object {
        private const val KEY_BASE_URL = "server_base_url"
        private const val KEY_SHOW_EMPTY = "show_empty_bottles"
        private const val KEY_AUTH_TOKEN = "auth_token"
        private const val KEY_USERNAME = "auth_username"
        private const val KEY_DISPLAY_NAME = "auth_display_name"
        private const val KEY_ROLE = "auth_role"
        const val DEFAULT_URL = "https://cavavin.baptiste.zip"
    }
}
