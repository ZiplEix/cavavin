package com.caveavin.app.data

enum class WineColor(val apiValue: String, val labelFr: String, val colorHex: Int) {
    RED("red", "Rouge", 0xFF9E2A3B.toInt()),
    WHITE("white", "Blanc", 0xFFD8C374.toInt()),
    ROSE("rose", "Rosé", 0xFFE08E9D.toInt()),
    SPARKLING("sparkling", "Pétillant", 0xFFC9A25B.toInt()),
    SWEET("sweet", "Liquoreux", 0xFFC88A2E.toInt());

    companion object {
        fun fromApi(value: String?): WineColor =
            entries.firstOrNull { it.apiValue.equals(value, ignoreCase = true) } ?: RED
    }
}

data class Bottle(
    val id: Long = 0,
    val barcode: String = "",
    val name: String = "",
    val displayName: String = "",
    val producer: String = "",
    val color: String = WineColor.RED.apiValue,
    val region: String = "",
    val vintage: Int? = null,
    val quantity: Int = 1,
    val location: String = "",
    val giftedBy: String = "",
    val purchaseDate: String = "",
    val priceCents: Int? = null,
    val drinkFrom: Int? = null,
    val drinkUntil: Int? = null,
    val notes: String = "",
    val imageUrl: String = ""
) {
    val effectiveName: String
        get() = displayName.trim().ifEmpty { name.trim() }
}

enum class BottleSort(val apiValue: String, val labelFr: String) {
    RECENT("recent", "Récents"),
    NAME("name", "Nom A–Z"),
    VINTAGE_ASC("vintage_asc", "Millésime ↑"),
    VINTAGE_DESC("vintage_desc", "Millésime ↓"),
    DRINK_UNTIL("drink_until", "À boire d'abord"),
    QUANTITY_DESC("quantity_desc", "Stock ↓")
}

data class AvailableFilters(
    val colors: List<String> = emptyList(),
    val regions: List<String> = emptyList(),
    val producers: List<String> = emptyList(),
    val locations: List<String> = emptyList(),
    val giftedBy: List<String> = emptyList(),
    val vintages: List<Int> = emptyList(),
    val hasReadyToDrink: Boolean = false
)

data class BottleListResult(
    val bottles: List<Bottle>,
    val totalBottles: Int,
    val totalRefs: Int,
    val availableFilters: AvailableFilters = AvailableFilters()
)

data class BarcodeLookup(
    val barcode: String,
    val found: Boolean,
    val source: String,
    val name: String,
    val displayName: String,
    val producer: String,
    val color: String,
    val region: String,
    val vintage: Int?,
    val imageUrl: String,
    val existingBottles: List<Bottle>
)

data class UserInfo(
    val id: Long,
    val username: String,
    val displayName: String,
    val role: String
)

data class LoginResult(
    val token: String,
    val user: UserInfo
)

data class ScanSession(
    val id: String,
    val mode: String,
    val status: String,
    val scanUrl: String,
    val barcode: String?,
    val lookup: BarcodeLookup?
)
