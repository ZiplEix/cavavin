package com.caveavin.app.data

import android.content.Context
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.HttpUrl
import okhttp3.MediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.util.concurrent.TimeUnit

class UnauthorizedException(message: String) : IOException(message)

class ApiClient(
    context: Context,
    private val baseUrlProvider: () -> String,
    private val tokenProvider: () -> String
) {

    private val client: OkHttpClient = Tls12Compat.apply(
        context.applicationContext,
        OkHttpClient.Builder()
            .connectTimeout(5, TimeUnit.SECONDS)
            .readTimeout(10, TimeUnit.SECONDS)
            .writeTimeout(10, TimeUnit.SECONDS)
    ).build()

    private val jsonMedia = MediaType.parse("application/json; charset=utf-8")

    private fun jsonBody(raw: String): RequestBody = RequestBody.create(jsonMedia, raw)

    private fun baseUrl(): String {
        val raw = baseUrlProvider().trim().trimEnd('/')
        if (raw.isEmpty()) throw IOException("URL du serveur non configurée")
        return raw
    }

    private fun requestBuilder(url: String, withAuth: Boolean = true): Request.Builder {
        val builder = Request.Builder().url(url)
        if (withAuth) {
            val token = tokenProvider().trim()
            if (token.isNotEmpty()) {
                builder.header("Authorization", "Bearer $token")
            }
        }
        return builder
    }

    suspend fun login(username: String, password: String): LoginResult = withContext(Dispatchers.IO) {
        val payload = JSONObject()
            .put("username", username.trim())
            .put("password", password)
            .toString()
        val req = requestBuilder(baseUrl() + "/api/auth/login", withAuth = false)
            .post(jsonBody(payload))
            .build()
        val obj = JSONObject(execute(req))
        LoginResult(
            token = obj.getString("token"),
            user = parseUser(obj.getJSONObject("user"))
        )
    }

    suspend fun me(): UserInfo = withContext(Dispatchers.IO) {
        val req = requestBuilder(baseUrl() + "/api/auth/me").get().build()
        parseUser(JSONObject(execute(req)))
    }

    suspend fun logout() = withContext(Dispatchers.IO) {
        val req = requestBuilder(baseUrl() + "/api/auth/logout")
            .post(jsonBody(""))
            .build()
        runCatching { execute(req) }
        Unit
    }

    suspend fun requestAccount(name: String, desiredUsername: String, message: String) =
        withContext(Dispatchers.IO) {
            val payload = JSONObject()
                .put("name", name.trim())
                .put("desired_username", desiredUsername.trim())
                .put("message", message.trim())
                .toString()
            val req = requestBuilder(baseUrl() + "/api/account-requests", withAuth = false)
                .post(jsonBody(payload))
                .build()
            execute(req)
            Unit
        }

    suspend fun listBottles(
        query: String = "",
        color: String = "",
        region: String = "",
        producer: String = "",
        location: String = "",
        giftedBy: String = "",
        vintage: Int? = null,
        readyToDrink: Boolean = false,
        sort: String = "",
        inStockOnly: Boolean = true
    ): BottleListResult = withContext(Dispatchers.IO) {
        val parsed = HttpUrl.parse(baseUrl() + "/api/bottles")
            ?: throw IOException("URL du serveur invalide : ${baseUrl()}")
        val url = parsed.newBuilder()
            .addQueryParameter("in_stock", inStockOnly.toString())
            .apply {
                if (query.isNotBlank()) addQueryParameter("q", query.trim())
                if (color.isNotBlank()) addQueryParameter("color", color)
                if (region.isNotBlank()) addQueryParameter("region", region)
                if (producer.isNotBlank()) addQueryParameter("producer", producer)
                if (location.isNotBlank()) addQueryParameter("location", location)
                if (giftedBy.isNotBlank()) addQueryParameter("gifted_by", giftedBy)
                if (vintage != null) addQueryParameter("vintage", vintage.toString())
                if (readyToDrink) addQueryParameter("ready", "true")
                if (sort.isNotBlank() && sort != BottleSort.RECENT.apiValue) addQueryParameter("sort", sort)
            }
            .build()

        val builder = Request.Builder().url(url).get()
        val token = tokenProvider().trim()
        if (token.isNotEmpty()) builder.header("Authorization", "Bearer $token")

        val body = execute(builder.build())
        val obj = JSONObject(body)
        val arr = obj.optJSONArray("bottles") ?: JSONArray()
        val list = buildList {
            for (i in 0 until arr.length()) {
                add(parseBottle(arr.getJSONObject(i)))
            }
        }
        val filtersObj = obj.optJSONObject("available_filters")
        val available = if (filtersObj != null) {
            parseAvailableFilters(filtersObj)
        } else {
            AvailableFilters(
                colors = list.map { it.color }.distinct(),
                regions = list.mapNotNull { it.region.trim().takeIf { r -> r.isNotEmpty() } }.distinct().sorted(),
                producers = list.mapNotNull { it.producer.trim().takeIf { p -> p.isNotEmpty() } }.distinct().sorted(),
                locations = list.mapNotNull { it.location.trim().takeIf { l -> l.isNotEmpty() } }.distinct().sorted(),
                giftedBy = list.mapNotNull { it.giftedBy.trim().takeIf { g -> g.isNotEmpty() } }.distinct().sorted(),
                vintages = list.mapNotNull { it.vintage }.distinct().sortedDescending(),
                hasReadyToDrink = false
            )
        }
        BottleListResult(
            bottles = list,
            totalBottles = obj.optInt("total_bottles", list.sumOf { it.quantity }),
            totalRefs = obj.optInt("total_refs", list.size),
            availableFilters = available
        )
    }

    suspend fun createBottle(bottle: Bottle): Bottle = withContext(Dispatchers.IO) {
        val req = requestBuilder(baseUrl() + "/api/bottles")
            .post(jsonBody(bottleToJson(bottle).toString()))
            .build()
        parseBottle(JSONObject(execute(req)))
    }

    suspend fun updateBottle(id: Long, bottle: Bottle): Bottle = withContext(Dispatchers.IO) {
        val req = requestBuilder("${baseUrl()}/api/bottles/$id")
            .put(jsonBody(bottleToJson(bottle).toString()))
            .build()
        parseBottle(JSONObject(execute(req)))
    }

    suspend fun adjustQuantity(id: Long, delta: Int): Bottle = withContext(Dispatchers.IO) {
        val payload = JSONObject().put("delta", delta).toString()
        val req = requestBuilder("${baseUrl()}/api/bottles/$id/adjust")
            .post(jsonBody(payload))
            .build()
        parseBottle(JSONObject(execute(req)))
    }

    suspend fun deleteBottle(id: Long) = withContext(Dispatchers.IO) {
        val req = requestBuilder("${baseUrl()}/api/bottles/$id")
            .delete()
            .build()
        execute(req)
        Unit
    }

    suspend fun lookupBarcode(ean: String): BarcodeLookup = withContext(Dispatchers.IO) {
        val req = requestBuilder("${baseUrl()}/api/barcode/${ean.trim()}")
            .get()
            .build()
        parseLookup(JSONObject(execute(req)))
    }

    suspend fun createScanSession(mode: String): ScanSession = withContext(Dispatchers.IO) {
        val payload = JSONObject().put("mode", mode).toString()
        val req = requestBuilder("${baseUrl()}/api/scan-sessions")
            .post(jsonBody(payload))
            .build()
        parseScanSession(JSONObject(execute(req)))
    }

    suspend fun getScanSession(id: String): ScanSession = withContext(Dispatchers.IO) {
        val req = requestBuilder("${baseUrl()}/api/scan-sessions/$id", withAuth = false)
            .get()
            .build()
        parseScanSession(JSONObject(execute(req)))
    }

    private fun execute(req: Request): String {
        client.newCall(req).execute().use { resp ->
            val raw = resp.body()?.string().orEmpty()
            if (!resp.isSuccessful) {
                val msg = runCatching { JSONObject(raw).optString("error") }.getOrNull()
                    ?.takeIf { it.isNotBlank() }
                    ?: "Erreur HTTP ${resp.code()}"
                if (resp.code() == 401) {
                    throw UnauthorizedException(msg)
                }
                throw IOException(msg)
            }
            return raw
        }
    }

    private fun parseAvailableFilters(obj: JSONObject): AvailableFilters {
        fun stringList(key: String): List<String> {
            val arr = obj.optJSONArray(key) ?: return emptyList()
            return buildList {
                for (i in 0 until arr.length()) {
                    val v = arr.optString(i, "").trim()
                    if (v.isNotEmpty()) add(v)
                }
            }
        }
        val vintagesArr = obj.optJSONArray("vintages")
        val vintages = buildList {
            if (vintagesArr != null) {
                for (i in 0 until vintagesArr.length()) {
                    add(vintagesArr.optInt(i))
                }
            }
        }
        return AvailableFilters(
            colors = stringList("colors"),
            regions = stringList("regions"),
            producers = stringList("producers"),
            locations = stringList("locations"),
            giftedBy = stringList("gifted_by"),
            vintages = vintages,
            hasReadyToDrink = obj.optBoolean("has_ready_to_drink", false)
        )
    }

    private fun parseUser(obj: JSONObject): UserInfo = UserInfo(
        id = obj.optLong("id", 0L),
        username = obj.optString("username", ""),
        displayName = obj.optString("display_name", ""),
        role = obj.optString("role", "user")
    )

    private fun bottleToJson(b: Bottle): JSONObject = JSONObject().apply {
        put("barcode", b.barcode)
        put("name", b.name)
        put("display_name", b.displayName)
        put("producer", b.producer)
        put("color", b.color)
        put("region", b.region)
        if (b.vintage != null) put("vintage", b.vintage) else put("vintage", JSONObject.NULL)
        put("quantity", b.quantity)
        put("location", b.location)
        put("gifted_by", b.giftedBy)
        put("purchase_date", b.purchaseDate)
        if (b.priceCents != null) put("price_cents", b.priceCents) else put("price_cents", JSONObject.NULL)
        if (b.drinkFrom != null) put("drink_from", b.drinkFrom) else put("drink_from", JSONObject.NULL)
        if (b.drinkUntil != null) put("drink_until", b.drinkUntil) else put("drink_until", JSONObject.NULL)
        put("notes", b.notes)
        put("image_url", b.imageUrl)
    }

    private fun parseBottle(obj: JSONObject): Bottle = Bottle(
        id = obj.optLong("id", 0L),
        barcode = obj.optString("barcode", ""),
        name = obj.optString("name", ""),
        displayName = obj.optString("display_name", ""),
        producer = obj.optString("producer", ""),
        color = obj.optString("color", WineColor.RED.apiValue),
        region = obj.optString("region", ""),
        vintage = obj.optNullableInt("vintage"),
        quantity = obj.optInt("quantity", 0),
        location = obj.optString("location", ""),
        giftedBy = obj.optString("gifted_by", ""),
        purchaseDate = obj.optString("purchase_date", ""),
        priceCents = obj.optNullableInt("price_cents"),
        drinkFrom = obj.optNullableInt("drink_from"),
        drinkUntil = obj.optNullableInt("drink_until"),
        notes = obj.optString("notes", ""),
        imageUrl = obj.optString("image_url", "")
    )

    private fun parseLookup(obj: JSONObject): BarcodeLookup {
        val arr = obj.optJSONArray("existing_bottles") ?: JSONArray()
        val existing = buildList {
            for (i in 0 until arr.length()) {
                add(parseBottle(arr.getJSONObject(i)))
            }
        }
        return BarcodeLookup(
            barcode = obj.optString("barcode", ""),
            found = obj.optBoolean("found", false),
            source = obj.optString("source", "none"),
            name = obj.optString("name", ""),
            displayName = obj.optString("display_name", ""),
            producer = obj.optString("producer", ""),
            color = obj.optString("color", WineColor.RED.apiValue),
            region = obj.optString("region", ""),
            vintage = obj.optNullableInt("vintage"),
            imageUrl = obj.optString("image_url", ""),
            existingBottles = existing
        )
    }

    private fun parseScanSession(obj: JSONObject): ScanSession = ScanSession(
        id = obj.optString("id", ""),
        mode = obj.optString("mode", "add"),
        status = obj.optString("status", "waiting"),
        scanUrl = obj.optString("scan_url", ""),
        barcode = obj.optString("barcode", "").takeIf { it.isNotBlank() },
        lookup = obj.optJSONObject("lookup")?.let { parseLookup(it) }
    )

    private fun JSONObject.optNullableInt(key: String): Int? =
        if (has(key) && !isNull(key)) optInt(key) else null
}
