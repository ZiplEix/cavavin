package com.caveavin.app

import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.ColorDrawable
import android.graphics.drawable.GradientDrawable
import android.os.Bundle
import android.text.Editable
import android.text.TextWatcher
import android.view.Gravity
import android.view.LayoutInflater
import android.view.View
import android.view.Window
import android.view.WindowManager
import android.view.inputmethod.InputMethodManager
import android.widget.LinearLayout
import android.widget.TextView
import android.widget.Toast
import androidx.appcompat.app.AppCompatActivity
import androidx.appcompat.app.AppCompatDialog
import androidx.lifecycle.lifecycleScope
import androidx.recyclerview.widget.LinearLayoutManager
import com.caveavin.app.data.ApiClient
import com.caveavin.app.data.AppRelease
import com.caveavin.app.data.AppUpdater
import com.caveavin.app.data.AvailableFilters
import com.caveavin.app.data.BarcodeLookup
import com.caveavin.app.data.Bottle
import com.caveavin.app.data.BottleSort
import com.caveavin.app.data.ServerPrefs
import com.caveavin.app.data.UnauthorizedException
import com.caveavin.app.data.WineColor
import com.caveavin.app.databinding.ActivityMainBinding
import com.caveavin.app.databinding.DialogBottleFormBinding
import com.caveavin.app.databinding.DialogFiltersBinding
import com.caveavin.app.databinding.DialogQrScanBinding
import com.caveavin.app.databinding.DialogRemovePickerBinding
import com.caveavin.app.databinding.DialogSettingsBinding
import com.caveavin.app.ui.BottleAdapter
import com.caveavin.app.ui.QrCodeGenerator
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlin.math.roundToInt

class MainActivity : AppCompatActivity() {

    private lateinit var binding: ActivityMainBinding
    private lateinit var prefs: ServerPrefs
    private lateinit var api: ApiClient
    private lateinit var updater: AppUpdater
    private lateinit var adapter: BottleAdapter

    private var availableUpdate: AppRelease? = null
    private var isDownloadingUpdate: Boolean = false
    private var availableFilters: AvailableFilters = AvailableFilters()
    private var selectedColor: String = ""
    private var selectedRegion: String = ""
    private var selectedProducer: String = ""
    private var selectedLocation: String = ""
    private var selectedGiftedBy: String = ""
    private var selectedVintage: Int? = null
    private var onlyReadyToDrink: Boolean = false
    private var selectedSort: BottleSort = BottleSort.RECENT
    private var searchJob: Job? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)

        binding = ActivityMainBinding.inflate(layoutInflater)
        setContentView(binding.root)
        enableImmersiveMode()

        prefs = ServerPrefs(this)
        api = ApiClient(this, { prefs.baseUrl }, { prefs.authToken })
        updater = AppUpdater(this) { prefs.baseUrl }

        setupAuthUi()
        setupList()
        setupActions()

        refreshScreenState()
        checkForUpdates(silent = true)
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (hasFocus) enableImmersiveMode()
    }

    @Suppress("DEPRECATION")
    private fun enableImmersiveMode() {
        window.decorView.systemUiVisibility = (
            View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                or View.SYSTEM_UI_FLAG_FULLSCREEN
                or View.SYSTEM_UI_FLAG_HIDE_NAVIGATION
                or View.SYSTEM_UI_FLAG_LAYOUT_STABLE
                or View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN
                or View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION
            )
    }

    private fun hideKeyboard() {
        currentFocus?.let { v ->
            val imm = getSystemService(INPUT_METHOD_SERVICE) as? InputMethodManager
            imm?.hideSoftInputFromWindow(v.windowToken, 0)
            v.clearFocus()
        }
    }

    // ==================== AUTH SCREEN ====================

    private fun setupAuthUi() {
        fun selectTab(isLogin: Boolean) {
            binding.loginPanel.visibility = if (isLogin) View.VISIBLE else View.GONE
            binding.requestPanel.visibility = if (isLogin) View.GONE else View.VISIBLE
            binding.authStatusText.visibility = View.GONE

            styleAuthTab(binding.tabLoginBtn, isLogin)
            styleAuthTab(binding.tabRequestBtn, !isLogin)
        }

        binding.tabLoginBtn.setOnClickListener { selectTab(true) }
        binding.tabRequestBtn.setOnClickListener { selectTab(false) }
        binding.authSettingsBtn.setOnClickListener { openSettingsDialog() }

        binding.loginSubmitBtn.setOnClickListener {
            val user = binding.loginUsernameInput.text?.toString()?.trim().orEmpty()
            val pass = binding.loginPasswordInput.text?.toString().orEmpty()
            if (user.isEmpty() || pass.isEmpty()) {
                showAuthStatus("Entrez votre identifiant et mot de passe.", isError = true)
                return@setOnClickListener
            }
            hideKeyboard()
            showAuthStatus("Connexion en cours…", isError = false)
            lifecycleScope.launch {
                runCatching { api.login(user, pass) }
                    .onSuccess { res ->
                        prefs.saveLogin(res)
                        binding.loginPasswordInput.setText("")
                        binding.authStatusText.visibility = View.GONE
                        refreshScreenState()
                    }
                    .onFailure { err ->
                        showAuthStatus(err.message ?: "Connexion impossible", isError = true)
                    }
            }
        }

        binding.reqSubmitBtn.setOnClickListener {
            val name = binding.reqNameInput.text?.toString()?.trim().orEmpty()
            val desired = binding.reqUsernameInput.text?.toString()?.trim().orEmpty()
            val msg = binding.reqMessageInput.text?.toString()?.trim().orEmpty()
            if (name.isEmpty()) {
                showAuthStatus("Indiquez au moins votre prénom ou le nom de votre cave.", isError = true)
                return@setOnClickListener
            }
            hideKeyboard()
            showAuthStatus("Envoi de la demande…", isError = false)
            lifecycleScope.launch {
                runCatching { api.requestAccount(name, desired, msg) }
                    .onSuccess {
                        binding.reqNameInput.setText("")
                        binding.reqUsernameInput.setText("")
                        binding.reqMessageInput.setText("")
                        showAuthStatus(
                            "Demande envoyée ! L'administrateur a été prévenu sur Discord et va créer votre compte.",
                            isError = false
                        )
                    }
                    .onFailure { err ->
                        showAuthStatus("Erreur : ${err.message}", isError = true)
                    }
            }
        }

        selectTab(true)
    }

    private fun styleAuthTab(tv: TextView, active: Boolean) {
        tv.background = GradientDrawable().apply {
            cornerRadius = dp(10).toFloat()
            setColor(if (active) 0xFFA8294A.toInt() else Color.TRANSPARENT)
        }
        tv.setTextColor(if (active) Color.WHITE else 0xFFA8969F.toInt())
    }

    private fun showAuthStatus(text: String, isError: Boolean) {
        binding.authStatusText.visibility = View.VISIBLE
        binding.authStatusText.text = text
        binding.authStatusText.setTextColor(if (isError) 0xFFFF9AA8.toInt() else 0xFF8FE3B5.toInt())
    }

    private fun refreshScreenState() {
        binding.authServerHint.text = "Serveur : ${prefs.baseUrl}"
        if (prefs.isLoggedIn) {
            binding.authView.visibility = View.GONE
            binding.cellarView.visibility = View.VISIBLE
            updateHeaderTitle()
            loadBottles()
            lifecycleScope.launch {
                runCatching { api.me() }
                    .onSuccess { u ->
                        prefs.displayName = u.displayName
                        prefs.username = u.username
                        prefs.role = u.role
                        updateHeaderTitle()
                    }
                    .onFailure { err ->
                        if (err is UnauthorizedException) handleUnauthorized()
                    }
            }
        } else {
            binding.cellarView.visibility = View.GONE
            binding.authView.visibility = View.VISIBLE
        }
    }

    private fun updateHeaderTitle() {
        val name = prefs.displayName.ifBlank { prefs.username }
        binding.headerTitle.text = if (name.isNotBlank()) "Cave de $name" else "Ma Cave à Vin"
    }

    private fun handleUnauthorized() {
        prefs.clearAuth()
        toast("Session expirée, veuillez vous reconnecter")
        refreshScreenState()
    }

    // ==================== CELLAR LIST & FILTERS ====================

    private fun setupList() {
        adapter = BottleAdapter(
            onClick = { bottle -> openBottleForm(existing = bottle) },
            onAdjust = { bottle, delta -> adjustBottle(bottle, delta) }
        )
        binding.bottleRecycler.layoutManager = LinearLayoutManager(this)
        binding.bottleRecycler.adapter = adapter
    }

    private fun renderDynamicFilters(filters: AvailableFilters) {
        availableFilters = filters

        // Clear any selected filter that is no longer available in stock
        var needsReload = false
        if (selectedColor.isNotEmpty() && filters.colors.none { it.equals(selectedColor, ignoreCase = true) }) {
            selectedColor = ""
            needsReload = true
        }
        if (selectedRegion.isNotEmpty() && filters.regions.none { it.equals(selectedRegion, ignoreCase = true) }) {
            selectedRegion = ""
            needsReload = true
        }
        if (selectedProducer.isNotEmpty() && filters.producers.none { it.equals(selectedProducer, ignoreCase = true) }) {
            selectedProducer = ""
            needsReload = true
        }
        if (selectedLocation.isNotEmpty() && filters.locations.none { it.equals(selectedLocation, ignoreCase = true) }) {
            selectedLocation = ""
            needsReload = true
        }
        if (selectedGiftedBy.isNotEmpty() && filters.giftedBy.none { it.equals(selectedGiftedBy, ignoreCase = true) }) {
            selectedGiftedBy = ""
            needsReload = true
        }
        if (selectedVintage != null && selectedVintage !in filters.vintages) {
            selectedVintage = null
            needsReload = true
        }
        if (onlyReadyToDrink && !filters.hasReadyToDrink) {
            onlyReadyToDrink = false
            needsReload = true
        }
        if (needsReload) {
            loadBottles()
            return
        }

        // 1. Dynamic Color strip (shown as soon as at least 1 color or ready-to-drink exists)
        binding.colorFilterContainer.removeAllViews()
        val showColorBar = filters.colors.isNotEmpty() || filters.hasReadyToDrink
        binding.colorFilterScroll.visibility = if (showColorBar) View.VISIBLE else View.GONE
        if (showColorBar) {
            if (filters.colors.isNotEmpty()) {
                val (allPill, allTv) = createPill("Tous", null) {
                    selectedColor = ""
                    loadBottles()
                }
                stylePill(allPill, allTv, selectedColor.isEmpty())
                binding.colorFilterContainer.addView(allPill)

                filters.colors.forEach { apiColor ->
                    val wc = WineColor.fromApi(apiColor)
                    val (pill, tv) = createPill(wc.labelFr, wc.colorHex) {
                        selectedColor = if (selectedColor == wc.apiValue) "" else wc.apiValue
                        loadBottles()
                    }
                    stylePill(pill, tv, selectedColor.equals(wc.apiValue, ignoreCase = true))
                    binding.colorFilterContainer.addView(pill)
                }
            }

            if (filters.hasReadyToDrink) {
                val (readyPill, readyTv) = createPill("À boire", 0xFF7BE0A3.toInt()) {
                    onlyReadyToDrink = !onlyReadyToDrink
                    loadBottles()
                }
                styleAccentPill(readyPill, readyTv, onlyReadyToDrink, activeBg = 0xFF215B3E.toInt(), activeStroke = 0xFF4CAF7D.toInt())
                binding.colorFilterContainer.addView(readyPill)
            }
        }

        // 2. Dynamic Region strip (only available regions: Bordeaux, Côtes du Rhône, …)
        binding.regionFilterContainer.removeAllViews()
        val showRegions = filters.regions.isNotEmpty()
        binding.regionFilterScroll.visibility = if (showRegions) View.VISIBLE else View.GONE
        if (showRegions) {
            val (allRegPill, allRegTv) = createPill("Toutes régions", null) {
                selectedRegion = ""
                loadBottles()
            }
            styleAccentPill(allRegPill, allRegTv, selectedRegion.isEmpty(), activeBg = 0xFF5A3B22.toInt(), activeStroke = 0xFFDFB976.toInt())
            binding.regionFilterContainer.addView(allRegPill)

            filters.regions.forEach { reg ->
                val active = selectedRegion.equals(reg, ignoreCase = true)
                val (pill, tv) = createPill(reg, null) {
                    selectedRegion = if (active) "" else reg
                    loadBottles()
                }
                styleAccentPill(pill, tv, active, activeBg = 0xFF5A3B22.toInt(), activeStroke = 0xFFDFB976.toInt())
                binding.regionFilterContainer.addView(pill)
            }
        }

        // 3. "Filtres" button next to search (always visible since sort is always available)
        binding.moreFiltersBtn.visibility = View.VISIBLE
        val extraActiveCount = listOf(
            selectedProducer.isNotEmpty(),
            selectedLocation.isNotEmpty(),
            selectedGiftedBy.isNotEmpty(),
            selectedVintage != null,
            onlyReadyToDrink,
            selectedSort != BottleSort.RECENT
        ).count { it }
        binding.moreFiltersText.text = if (extraActiveCount > 0) "Filtres ($extraActiveCount)" else "Filtres"
    }

    private fun openFiltersDialog() {
        val dlg = DialogFiltersBinding.inflate(LayoutInflater.from(this))
        var tmpSort = selectedSort
        var tmpRegion = selectedRegion
        var tmpProducer = selectedProducer
        var tmpLocation = selectedLocation
        var tmpGiftedBy = selectedGiftedBy
        var tmpVintage = selectedVintage
        var tmpReady = onlyReadyToDrink

        fun rebuildModalPills() {
            // Sort
            dlg.filterSortContainer.removeAllViews()
            BottleSort.entries.forEach { sortOpt ->
                val active = tmpSort == sortOpt
                val (p, tv) = createPill(sortOpt.labelFr, null) {
                    tmpSort = sortOpt
                    rebuildModalPills()
                }
                styleAccentPill(p, tv, active, activeBg = 0xFF5A3B22.toInt(), activeStroke = 0xFFDFB976.toInt())
                dlg.filterSortContainer.addView(p)
            }

            // Regions
            dlg.filterRegionContainer.removeAllViews()
            if (availableFilters.regions.isNotEmpty()) {
                dlg.filterRegionSection.visibility = View.VISIBLE
                val (allPill, allTv) = createPill("Toutes", null) {
                    tmpRegion = ""
                    rebuildModalPills()
                }
                stylePill(allPill, allTv, tmpRegion.isEmpty())
                dlg.filterRegionContainer.addView(allPill)

                availableFilters.regions.forEach { reg ->
                    val active = tmpRegion.equals(reg, ignoreCase = true)
                    val (p, tv) = createPill(reg, null) {
                        tmpRegion = if (active) "" else reg
                        rebuildModalPills()
                    }
                    stylePill(p, tv, active)
                    dlg.filterRegionContainer.addView(p)
                }
            } else {
                dlg.filterRegionSection.visibility = View.GONE
            }

            // Producers
            dlg.filterProducerContainer.removeAllViews()
            if (availableFilters.producers.isNotEmpty()) {
                dlg.filterProducerSection.visibility = View.VISIBLE
                val (allPill, allTv) = createPill("Tous", null) {
                    tmpProducer = ""
                    rebuildModalPills()
                }
                stylePill(allPill, allTv, tmpProducer.isEmpty())
                dlg.filterProducerContainer.addView(allPill)

                availableFilters.producers.forEach { prod ->
                    val active = tmpProducer.equals(prod, ignoreCase = true)
                    val (p, tv) = createPill(prod, null) {
                        tmpProducer = if (active) "" else prod
                        rebuildModalPills()
                    }
                    stylePill(p, tv, active)
                    dlg.filterProducerContainer.addView(p)
                }
            } else {
                dlg.filterProducerSection.visibility = View.GONE
            }

            // Locations
            dlg.filterLocationContainer.removeAllViews()
            if (availableFilters.locations.isNotEmpty()) {
                dlg.filterLocationSection.visibility = View.VISIBLE
                val (allPill, allTv) = createPill("Tous", null) {
                    tmpLocation = ""
                    rebuildModalPills()
                }
                stylePill(allPill, allTv, tmpLocation.isEmpty())
                dlg.filterLocationContainer.addView(allPill)

                availableFilters.locations.forEach { loc ->
                    val active = tmpLocation.equals(loc, ignoreCase = true)
                    val (p, tv) = createPill(loc, null) {
                        tmpLocation = if (active) "" else loc
                        rebuildModalPills()
                    }
                    stylePill(p, tv, active)
                    dlg.filterLocationContainer.addView(p)
                }
            } else {
                dlg.filterLocationSection.visibility = View.GONE
            }

            // Vintages
            dlg.filterVintageContainer.removeAllViews()
            if (availableFilters.vintages.isNotEmpty()) {
                dlg.filterVintageSection.visibility = View.VISIBLE
                val (allPill, allTv) = createPill("Toutes", null) {
                    tmpVintage = null
                    rebuildModalPills()
                }
                stylePill(allPill, allTv, tmpVintage == null)
                dlg.filterVintageContainer.addView(allPill)

                availableFilters.vintages.forEach { year ->
                    val active = tmpVintage == year
                    val (p, tv) = createPill(year.toString(), null) {
                        tmpVintage = if (active) null else year
                        rebuildModalPills()
                    }
                    stylePill(p, tv, active)
                    dlg.filterVintageContainer.addView(p)
                }
            } else {
                dlg.filterVintageSection.visibility = View.GONE
            }

            // Gifted By
            dlg.filterGiftedByContainer.removeAllViews()
            if (availableFilters.giftedBy.isNotEmpty()) {
                dlg.filterGiftedBySection.visibility = View.VISIBLE
                val (allPill, allTv) = createPill("Tous", null) {
                    tmpGiftedBy = ""
                    rebuildModalPills()
                }
                stylePill(allPill, allTv, tmpGiftedBy.isEmpty())
                dlg.filterGiftedByContainer.addView(allPill)

                availableFilters.giftedBy.forEach { g ->
                    val active = tmpGiftedBy.equals(g, ignoreCase = true)
                    val (p, tv) = createPill(g, null) {
                        tmpGiftedBy = if (active) "" else g
                        rebuildModalPills()
                    }
                    stylePill(p, tv, active)
                    dlg.filterGiftedByContainer.addView(p)
                }
            } else {
                dlg.filterGiftedBySection.visibility = View.GONE
            }

            // Ready to drink
            dlg.filterReadyContainer.removeAllViews()
            if (availableFilters.hasReadyToDrink) {
                dlg.filterReadySection.visibility = View.VISIBLE
                val (p, tv) = createPill("À boire maintenant", 0xFF7BE0A3.toInt()) {
                    tmpReady = !tmpReady
                    rebuildModalPills()
                }
                styleAccentPill(p, tv, tmpReady, activeBg = 0xFF215B3E.toInt(), activeStroke = 0xFF4CAF7D.toInt())
                dlg.filterReadyContainer.addView(p)
            } else {
                dlg.filterReadySection.visibility = View.GONE
            }
        }

        rebuildModalPills()
        val dialog = showRoundedDialog(dlg.root, widthRatio = 0.90)

        dlg.filterResetBtn.setOnClickListener {
            selectedColor = ""
            selectedRegion = ""
            selectedProducer = ""
            selectedLocation = ""
            selectedGiftedBy = ""
            selectedVintage = null
            onlyReadyToDrink = false
            selectedSort = BottleSort.RECENT
            dialog.dismiss()
            loadBottles()
        }
        dlg.filterApplyBtn.setOnClickListener {
            selectedSort = tmpSort
            selectedRegion = tmpRegion
            selectedProducer = tmpProducer
            selectedLocation = tmpLocation
            selectedGiftedBy = tmpGiftedBy
            selectedVintage = tmpVintage
            onlyReadyToDrink = tmpReady
            dialog.dismiss()
            loadBottles()
        }
    }

    private fun createPill(
        label: String,
        dotColor: Int?,
        onClick: () -> Unit
    ): Pair<LinearLayout, TextView> {
        val pill = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            isClickable = true
            isFocusable = true
            setPadding(dp(18), 0, dp(18), 0)
            layoutParams = LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT,
                dp(48)
            ).apply {
                marginEnd = dp(10)
            }
            setOnClickListener { onClick() }
        }

        if (dotColor != null) {
            val dot = View(this).apply {
                layoutParams = LinearLayout.LayoutParams(dp(10), dp(10)).apply {
                    marginEnd = dp(8)
                }
                background = GradientDrawable().apply {
                    shape = GradientDrawable.OVAL
                    setColor(dotColor)
                }
            }
            pill.addView(dot)
        }

        val tv = TextView(this).apply {
            text = label
            textSize = 16f
            typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
        }
        pill.addView(tv)
        return pill to tv
    }

    private fun stylePill(pill: LinearLayout, tv: TextView, active: Boolean) {
        styleAccentPill(pill, tv, active, activeBg = 0xFFA8294A.toInt(), activeStroke = 0xFFD44E70.toInt())
    }

    private fun styleAccentPill(
        pill: LinearLayout,
        tv: TextView,
        active: Boolean,
        activeBg: Int,
        activeStroke: Int
    ) {
        pill.background = GradientDrawable().apply {
            cornerRadius = dp(24).toFloat()
            if (active) {
                setColor(activeBg)
                setStroke(dp(1), activeStroke)
            } else {
                setColor(0xFF1C1519.toInt())
                setStroke(dp(1), 0xFF32262D.toInt())
            }
        }
        tv.setTextColor(if (active) Color.WHITE else 0xFFC5B4BD.toInt())
    }

    private fun setupActions() {
        binding.addBtn.setOnClickListener { startQrScanSession("add") }
        binding.removeBtn.setOnClickListener { startQrScanSession("remove") }
        binding.settingsBtn.setOnClickListener { openSettingsDialog() }
        binding.moreFiltersBtn.setOnClickListener { openFiltersDialog() }
        binding.refreshBtn.setOnClickListener {
            loadBottles()
            checkForUpdates(silent = true)
        }
        binding.updateInstallBtn.setOnClickListener {
            availableUpdate?.let { startUpdateDownload(it) }
        }

        binding.searchInput.addTextChangedListener(object : TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) = Unit
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) = Unit
            override fun afterTextChanged(s: Editable?) {
                searchJob?.cancel()
                searchJob = lifecycleScope.launch {
                    delay(250)
                    loadBottles()
                }
            }
        })
    }

    private fun loadBottles() {
        if (!prefs.isLoggedIn) return
        val query = binding.searchInput.text?.toString().orEmpty()
        lifecycleScope.launch {
            runCatching {
                api.listBottles(
                    query = query,
                    color = selectedColor,
                    region = selectedRegion,
                    producer = selectedProducer,
                    location = selectedLocation,
                    giftedBy = selectedGiftedBy,
                    vintage = selectedVintage,
                    readyToDrink = onlyReadyToDrink,
                    sort = selectedSort.apiValue,
                    inStockOnly = !prefs.showEmptyBottles
                )
            }.onSuccess { res ->
                binding.errorBanner.visibility = View.GONE
                val bottleWord = if (res.totalBottles > 1) "bouteilles" else "bouteille"
                val refWord = if (res.totalRefs > 1) "références" else "référence"
                binding.statsText.text = "${res.totalBottles} $bottleWord  •  ${res.totalRefs} $refWord"
                adapter.submitList(res.bottles)
                binding.emptyContainer.visibility = if (res.bottles.isEmpty()) View.VISIBLE else View.GONE
                renderDynamicFilters(res.availableFilters)
            }.onFailure { err ->
                if (err is UnauthorizedException) {
                    handleUnauthorized()
                    return@onFailure
                }
                binding.errorBanner.visibility = View.VISIBLE
                binding.errorBanner.text =
                    "Serveur injoignable (${prefs.baseUrl}) : ${err.message}. Touchez l'icône paramètres en haut à droite."
                binding.statsText.text = "Hors connexion"
            }
        }
    }

    private fun adjustBottle(bottle: Bottle, delta: Int) {
        lifecycleScope.launch {
            runCatching { api.adjustQuantity(bottle.id, delta) }
                .onSuccess { loadBottles() }
                .onFailure { err ->
                    if (err is UnauthorizedException) handleUnauthorized()
                    else toast("Erreur : ${err.message}")
                }
        }
    }

    private fun showRoundedDialog(view: View, widthRatio: Double? = null): AppCompatDialog {
        val dialog = AppCompatDialog(this, R.style.Theme_CaveAVin_Dialog)
        dialog.supportRequestWindowFeature(Window.FEATURE_NO_TITLE)
        dialog.setContentView(view)
        dialog.setCancelable(true)
        dialog.setCanceledOnTouchOutside(true)
        dialog.setOnDismissListener { enableImmersiveMode() }
        dialog.show()
        dialog.window?.apply {
            setBackgroundDrawable(ColorDrawable(Color.TRANSPARENT))
            decorView.setBackgroundColor(Color.TRANSPARENT)
            decorView.setPadding(0, 0, 0, 0)
            if (widthRatio != null) {
                setLayout(
                    (resources.displayMetrics.widthPixels * widthRatio).toInt(),
                    WindowManager.LayoutParams.WRAP_CONTENT
                )
            }
        }
        return dialog
    }

    private fun showConfirmDialog(
        title: String,
        message: String,
        confirmLabel: String,
        onConfirm: () -> Unit
    ) {
        val container = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setBackgroundResource(R.drawable.bg_modal)
            setPadding(dp(28), dp(26), dp(28), dp(24))
        }
        container.addView(TextView(this).apply {
            text = title
            setTextColor(0xFFFAF4F6.toInt())
            textSize = 23f
            typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
        })
        container.addView(TextView(this).apply {
            text = message
            setTextColor(0xFFA8969F.toInt())
            textSize = 17f
            layoutParams = LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT,
                LinearLayout.LayoutParams.WRAP_CONTENT
            ).apply { topMargin = dp(12) }
        })

        val actions = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.END
            layoutParams = LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT,
                LinearLayout.LayoutParams.WRAP_CONTENT
            ).apply { topMargin = dp(24) }
        }
        val cancelBtn = TextView(this).apply {
            text = "Annuler"
            setTextColor(0xFFD9CAD1.toInt())
            textSize = 17f
            typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
            gravity = Gravity.CENTER
            isClickable = true
            isFocusable = true
            setBackgroundResource(R.drawable.bg_btn_secondary)
            setPadding(dp(22), 0, dp(22), 0)
            layoutParams = LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT,
                dp(48)
            ).apply { marginEnd = dp(12) }
        }
        val confirmBtn = TextView(this).apply {
            text = confirmLabel
            setTextColor(Color.WHITE)
            textSize = 17f
            typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
            gravity = Gravity.CENTER
            isClickable = true
            isFocusable = true
            setBackgroundResource(R.drawable.bg_btn_remove)
            setPadding(dp(24), 0, dp(24), 0)
            layoutParams = LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT,
                dp(48)
            )
        }
        actions.addView(cancelBtn)
        actions.addView(confirmBtn)
        container.addView(actions)

        val confirmDialog = showRoundedDialog(container, widthRatio = 0.86)
        cancelBtn.setOnClickListener { confirmDialog.dismiss() }
        confirmBtn.setOnClickListener {
            confirmDialog.dismiss()
            onConfirm()
        }
    }

    private fun startQrScanSession(mode: String) {
        lifecycleScope.launch {
            val session = runCatching { api.createScanSession(mode) }
                .onFailure { err ->
                    if (err is UnauthorizedException) handleUnauthorized()
                    else toast("Impossible de créer la session : ${err.message}")
                }
                .getOrNull() ?: return@launch

            val qrBinding = DialogQrScanBinding.inflate(LayoutInflater.from(this@MainActivity))
            if (mode == "remove") {
                qrBinding.qrTitle.text = "Retirer une bouteille"
                qrBinding.qrManualBtn.text = "Choisir dans la cave (sans scanner)"
            } else {
                qrBinding.qrTitle.text = "Ajouter une bouteille"
                qrBinding.qrManualBtn.text = "Saisie manuelle (sans scanner)"
            }
            qrBinding.qrUrlText.text = session.scanUrl
            qrBinding.qrImage.setImageBitmap(QrCodeGenerator.generate(session.scanUrl, 420))

            val dialog = showRoundedDialog(qrBinding.root, widthRatio = 0.88)
            var pollJob: Job? = null

            qrBinding.qrManualBtn.setOnClickListener {
                dialog.dismiss()
                if (mode == "remove") openManualRemovePicker() else openBottleForm()
            }
            qrBinding.qrCancelBtn.setOnClickListener { dialog.dismiss() }
            dialog.setOnDismissListener {
                pollJob?.cancel()
                enableImmersiveMode()
            }

            pollJob = lifecycleScope.launch {
                while (isActive && dialog.isShowing) {
                    delay(1000)
                    val updated = runCatching { api.getScanSession(session.id) }.getOrNull() ?: continue
                    if (updated.status == "scanned" && !updated.barcode.isNullOrBlank()) {
                        dialog.dismiss()
                        handleScannedBarcode(mode, updated.barcode, updated.lookup)
                        break
                    }
                }
            }
        }
    }

    private fun openManualRemovePicker(
        bottlesOverride: List<Bottle>? = null,
        title: String = "Retirer une bouteille"
    ) {
        lifecycleScope.launch {
            val list = bottlesOverride ?: runCatching { api.listBottles(inStockOnly = true).bottles }
                .onFailure { err ->
                    if (err is UnauthorizedException) handleUnauthorized()
                    else toast("Erreur : ${err.message}")
                }
                .getOrNull() ?: return@launch

            if (list.isEmpty()) {
                toast("Aucune bouteille en stock à retirer")
                return@launch
            }

            val picker = DialogRemovePickerBinding.inflate(LayoutInflater.from(this@MainActivity))
            picker.pickerTitle.text = title
            val dialog = showRoundedDialog(picker.root, widthRatio = 0.90)
            picker.pickerCancelBtn.setOnClickListener { dialog.dismiss() }

            list.forEach { bottle ->
                val wineColor = WineColor.fromApi(bottle.color)
                val row = LinearLayout(this@MainActivity).apply {
                    orientation = LinearLayout.HORIZONTAL
                    gravity = Gravity.CENTER_VERTICAL
                    isClickable = true
                    isFocusable = true
                    setBackgroundResource(R.drawable.bg_card)
                    setPadding(dp(18), dp(16), dp(18), dp(16))
                    layoutParams = LinearLayout.LayoutParams(
                        LinearLayout.LayoutParams.MATCH_PARENT,
                        LinearLayout.LayoutParams.WRAP_CONTENT
                    ).apply { bottomMargin = dp(10) }
                }

                val dot = View(this@MainActivity).apply {
                    layoutParams = LinearLayout.LayoutParams(dp(12), dp(12)).apply { marginEnd = dp(14) }
                    background = GradientDrawable().apply {
                        shape = GradientDrawable.OVAL
                        setColor(wineColor.colorHex)
                    }
                }

                val info = LinearLayout(this@MainActivity).apply {
                    orientation = LinearLayout.VERTICAL
                    layoutParams = LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f)
                }

                val nameTv = TextView(this@MainActivity).apply {
                    text = bottle.effectiveName
                    setTextColor(0xFFFAF4F6.toInt())
                    textSize = 19f
                    typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
                }

                val subParts = buildList {
                    bottle.vintage?.let { add(it.toString()) }
                    if (bottle.location.isNotBlank()) add(bottle.location)
                    if (bottle.region.isNotBlank()) add(bottle.region)
                }
                val subTv = TextView(this@MainActivity).apply {
                    text = subParts.joinToString(" • ").ifEmpty { wineColor.labelFr }
                    setTextColor(0xFFA8969F.toInt())
                    textSize = 15f
                }
                info.addView(nameTv)
                info.addView(subTv)

                val stockBadge = TextView(this@MainActivity).apply {
                    text = "−1  (${bottle.quantity})"
                    setTextColor(Color.WHITE)
                    textSize = 16f
                    typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
                    setBackgroundResource(R.drawable.bg_btn_remove)
                    setPadding(dp(18), dp(10), dp(18), dp(10))
                }

                row.addView(dot)
                row.addView(info)
                row.addView(stockBadge)
                row.setOnClickListener {
                    adjustBottle(bottle, -1)
                    toast("−1 : ${bottle.effectiveName}")
                    dialog.dismiss()
                }
                picker.pickerListContainer.addView(row)
            }
        }
    }

    private fun handleScannedBarcode(mode: String, barcode: String, lookup: BarcodeLookup?) {
        if (mode == "remove") {
            val inStock = lookup?.existingBottles?.filter { it.quantity > 0 }.orEmpty()
            if (inStock.isEmpty()) {
                toast("Aucune bouteille en stock pour le code $barcode")
                return
            }
            openManualRemovePicker(
                bottlesOverride = inStock,
                title = "Retirer (code $barcode)"
            )
        } else {
            val prefill = Bottle(
                barcode = barcode,
                name = lookup?.name.orEmpty(),
                displayName = lookup?.displayName.orEmpty(),
                producer = lookup?.producer.orEmpty(),
                color = lookup?.color?.ifBlank { WineColor.RED.apiValue } ?: WineColor.RED.apiValue,
                region = lookup?.region.orEmpty(),
                vintage = lookup?.vintage,
                quantity = 1,
                imageUrl = lookup?.imageUrl.orEmpty()
            )
            openBottleForm(
                prefill = prefill,
                existingMatches = lookup?.existingBottles.orEmpty()
            )
        }
    }

    private fun openBottleForm(
        existing: Bottle? = null,
        prefill: Bottle? = null,
        existingMatches: List<Bottle> = emptyList()
    ) {
        val form = DialogBottleFormBinding.inflate(LayoutInflater.from(this))
        val isEdit = existing != null
        val seed = existing ?: prefill ?: Bottle()

        form.formTitle.text = if (isEdit) "Modifier la bouteille" else "Nouvelle bouteille"

        var chosenColor = WineColor.fromApi(seed.color)
        val formColorPills = mutableMapOf<WineColor, Pair<LinearLayout, TextView>>()

        fun refreshFormColors() {
            formColorPills.forEach { (c, pair) ->
                stylePill(pair.first, pair.second, c == chosenColor)
            }
        }

        WineColor.entries.forEach { wc ->
            val (pill, tv) = createPill(wc.labelFr, wc.colorHex) {
                chosenColor = wc
                refreshFormColors()
            }
            formColorPills[wc] = pill to tv
            form.formColorContainer.addView(pill)
        }
        refreshFormColors()

        form.inputName.setText(seed.name)
        form.inputDisplayName.setText(seed.displayName)
        form.inputBarcode.setText(seed.barcode)
        form.inputProducer.setText(seed.producer)
        form.inputRegion.setText(seed.region)
        form.inputVintage.setText(seed.vintage?.toString().orEmpty())
        form.inputQuantity.setText(seed.quantity.toString())
        form.inputLocation.setText(seed.location)
        form.inputGiftedBy.setText(seed.giftedBy)
        form.inputPrice.setText(seed.priceCents?.let { String.format("%.2f", it / 100.0) }.orEmpty())
        form.inputPurchaseDate.setText(seed.purchaseDate)
        form.inputDrinkFrom.setText(seed.drinkFrom?.toString().orEmpty())
        form.inputDrinkUntil.setText(seed.drinkUntil?.toString().orEmpty())
        form.inputNotes.setText(seed.notes)

        val dialog = showRoundedDialog(form.root, widthRatio = 0.92)

        if (!isEdit && existingMatches.isNotEmpty()) {
            val match = existingMatches.first()
            form.existingBanner.visibility = View.VISIBLE
            form.existingBannerText.text =
                "Déjà en cave : ${match.effectiveName} (stock : ${match.quantity}). Ajoutez +1 ou créez une nouvelle entrée."
            form.quickIncrementBtn.setOnClickListener {
                adjustBottle(match, +1)
                toast("+1 : ${match.effectiveName}")
                dialog.dismiss()
            }
        }

        form.lookupBarcodeBtn.setOnClickListener {
            val ean = form.inputBarcode.text?.toString()?.trim().orEmpty()
            if (ean.isEmpty()) {
                toast("Entrez un code-barres d'abord")
                return@setOnClickListener
            }
            lifecycleScope.launch {
                runCatching { api.lookupBarcode(ean) }
                    .onSuccess { res ->
                        if (res.found) {
                            if (form.inputName.text.isNullOrBlank()) form.inputName.setText(res.name)
                            if (form.inputDisplayName.text.isNullOrBlank()) form.inputDisplayName.setText(res.displayName)
                            if (form.inputProducer.text.isNullOrBlank()) form.inputProducer.setText(res.producer)
                            if (form.inputRegion.text.isNullOrBlank()) form.inputRegion.setText(res.region)
                            if (res.vintage != null && form.inputVintage.text.isNullOrBlank()) {
                                form.inputVintage.setText(res.vintage.toString())
                            }
                            chosenColor = WineColor.fromApi(res.color)
                            refreshFormColors()
                            toast("Infos trouvées (${res.source})")
                        } else {
                            toast("Code-barres inconnu, complétez manuellement")
                        }
                    }
                    .onFailure { err ->
                        if (err is UnauthorizedException) {
                            dialog.dismiss()
                            handleUnauthorized()
                        } else {
                            toast("Erreur recherche : ${err.message}")
                        }
                    }
            }
        }

        if (isEdit) {
            form.deleteBtn.visibility = View.VISIBLE
            form.deleteBtn.setOnClickListener {
                showConfirmDialog(
                    title = "Supprimer cette fiche ?",
                    message = "Supprimer définitivement « ${existing!!.effectiveName} » ?",
                    confirmLabel = "Supprimer"
                ) {
                    lifecycleScope.launch {
                        runCatching { api.deleteBottle(existing.id) }
                            .onSuccess {
                                dialog.dismiss()
                                loadBottles()
                            }
                            .onFailure { err ->
                                if (err is UnauthorizedException) {
                                    dialog.dismiss()
                                    handleUnauthorized()
                                } else {
                                    toast("Erreur : ${err.message}")
                                }
                            }
                    }
                }
            }
        }

        form.cancelBtn.setOnClickListener { dialog.dismiss() }
        form.saveBtn.setOnClickListener {
            val name = form.inputName.text?.toString()?.trim().orEmpty()
            if (name.isEmpty()) {
                form.inputName.error = "Obligatoire"
                return@setOnClickListener
            }

            val priceCents = form.inputPrice.text?.toString()?.trim()
                ?.replace(',', '.')
                ?.toDoubleOrNull()
                ?.let { (it * 100.0).roundToInt() }

            val payload = Bottle(
                id = existing?.id ?: 0L,
                barcode = form.inputBarcode.text?.toString()?.trim().orEmpty(),
                name = name,
                displayName = form.inputDisplayName.text?.toString()?.trim().orEmpty(),
                producer = form.inputProducer.text?.toString()?.trim().orEmpty(),
                color = chosenColor.apiValue,
                region = form.inputRegion.text?.toString()?.trim().orEmpty(),
                vintage = form.inputVintage.text?.toString()?.trim()?.toIntOrNull(),
                quantity = form.inputQuantity.text?.toString()?.trim()?.toIntOrNull()?.coerceAtLeast(0) ?: 1,
                location = form.inputLocation.text?.toString()?.trim().orEmpty(),
                giftedBy = form.inputGiftedBy.text?.toString()?.trim().orEmpty(),
                purchaseDate = form.inputPurchaseDate.text?.toString()?.trim().orEmpty(),
                priceCents = priceCents,
                drinkFrom = form.inputDrinkFrom.text?.toString()?.trim()?.toIntOrNull(),
                drinkUntil = form.inputDrinkUntil.text?.toString()?.trim()?.toIntOrNull(),
                notes = form.inputNotes.text?.toString()?.trim().orEmpty(),
                imageUrl = seed.imageUrl
            )

            lifecycleScope.launch {
                runCatching {
                    if (isEdit) api.updateBottle(existing!!.id, payload)
                    else api.createBottle(payload)
                }.onSuccess {
                    dialog.dismiss()
                    loadBottles()
                }.onFailure { err ->
                    if (err is UnauthorizedException) {
                        dialog.dismiss()
                        handleUnauthorized()
                    } else {
                        toast("Erreur enregistrement : ${err.message}")
                    }
                }
            }
        }
    }

    private fun openSettingsDialog() {
        val form = DialogSettingsBinding.inflate(LayoutInflater.from(this))
        form.serverUrlInput.setText(prefs.baseUrl)
        form.showEmptyCheck.isChecked = prefs.showEmptyBottles

        val dialog = showRoundedDialog(form.root, widthRatio = 0.88)

        if (prefs.isLoggedIn) {
            form.accountSection.visibility = View.VISIBLE
            form.accountNameText.text = prefs.displayName.ifBlank { prefs.username }
            val roleLabel = if (prefs.role == "admin") "Administrateur" else "Membre"
            form.accountUserText.text = "@${prefs.username} • $roleLabel"
            form.logoutBtn.setOnClickListener {
                lifecycleScope.launch {
                    api.logout()
                    prefs.clearAuth()
                    dialog.dismiss()
                    refreshScreenState()
                }
            }
        }

        form.appVersionText.text = "Version ${BuildConfig.VERSION_NAME} (build ${BuildConfig.VERSION_CODE})"
        form.checkUpdateBtn.setOnClickListener {
            dialog.dismiss()
            checkForUpdates(silent = false)
        }

        form.settingsCancelBtn.setOnClickListener { dialog.dismiss() }
        form.settingsSaveBtn.setOnClickListener {
            val url = form.serverUrlInput.text?.toString()?.trim().orEmpty()
            if (url.isNotEmpty()) {
                prefs.baseUrl = url
            }
            prefs.showEmptyBottles = form.showEmptyCheck.isChecked
            dialog.dismiss()
            refreshScreenState()
            checkForUpdates(silent = true)
        }
    }

    // ==================== OTA UPDATES ====================

    private fun checkForUpdates(silent: Boolean) {
        lifecycleScope.launch {
            runCatching { updater.fetchLatest() }
                .onSuccess { release ->
                    if (release != null && release.versionCode > BuildConfig.VERSION_CODE) {
                        availableUpdate = release
                        binding.updateBanner.visibility = View.VISIBLE
                        binding.updateTitleText.text = "Mise à jour v${release.versionName} disponible"
                        binding.updateSubtitleText.text =
                            release.changelog.ifBlank { "Nouvelle version prête à installer." }
                        if (!silent && !prefs.isLoggedIn) {
                            startUpdateDownload(release)
                        }
                    } else {
                        availableUpdate = null
                        binding.updateBanner.visibility = View.GONE
                        if (!silent) toast("Votre application est déjà à jour (v${BuildConfig.VERSION_NAME})")
                    }
                }
                .onFailure { err ->
                    if (!silent) toast("Vérification MAJ impossible : ${err.message}")
                }
        }
    }

    private fun startUpdateDownload(release: AppRelease) {
        if (isDownloadingUpdate) return
        if (updater.needsInstallPermission(this)) {
            toast("Autorisez l'installation d'applications puis réessayez")
            updater.openInstallPermissionSettings(this)
            return
        }

        isDownloadingUpdate = true
        binding.updateInstallBtn.isEnabled = false
        binding.updateInstallBtn.text = "0 %"

        lifecycleScope.launch {
            runCatching {
                updater.downloadAndVerify(this@MainActivity, release) { pct ->
                    binding.updateInstallBtn.text = "$pct %"
                }
            }.onSuccess { apkFile ->
                isDownloadingUpdate = false
                binding.updateInstallBtn.isEnabled = true
                binding.updateInstallBtn.text = "Installer"
                updater.launchInstaller(this@MainActivity, apkFile)
            }.onFailure { err ->
                isDownloadingUpdate = false
                binding.updateInstallBtn.isEnabled = true
                binding.updateInstallBtn.text = "Mettre à jour"
                toast("Erreur mise à jour : ${err.message}")
            }
        }
    }

    private fun dp(value: Int): Int = (value * resources.displayMetrics.density).roundToInt()

    private fun toast(msg: String) {
        Toast.makeText(this, msg, Toast.LENGTH_SHORT).show()
    }
}
