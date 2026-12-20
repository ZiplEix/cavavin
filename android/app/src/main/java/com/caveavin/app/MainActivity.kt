package com.caveavin.app

import android.app.AlertDialog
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
import android.view.WindowManager
import android.view.inputmethod.InputMethodManager
import android.widget.LinearLayout
import android.widget.TextView
import android.widget.Toast
import androidx.appcompat.app.AppCompatActivity
import androidx.lifecycle.lifecycleScope
import androidx.recyclerview.widget.GridLayoutManager
import com.caveavin.app.data.ApiClient
import com.caveavin.app.data.BarcodeLookup
import com.caveavin.app.data.Bottle
import com.caveavin.app.data.ServerPrefs
import com.caveavin.app.data.UnauthorizedException
import com.caveavin.app.data.WineColor
import com.caveavin.app.databinding.ActivityMainBinding
import com.caveavin.app.databinding.DialogBottleFormBinding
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
    private lateinit var adapter: BottleAdapter

    private var selectedColor: String = ""
    private var searchJob: Job? = null
    private val filterPills = mutableMapOf<String, Pair<LinearLayout, TextView>>()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)

        binding = ActivityMainBinding.inflate(layoutInflater)
        setContentView(binding.root)
        enableImmersiveMode()

        prefs = ServerPrefs(this)
        api = ApiClient({ prefs.baseUrl }, { prefs.authToken })

        setupAuthUi()
        setupList()
        setupColorFilters()
        setupActions()

        refreshScreenState()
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
        binding.bottleRecycler.layoutManager = GridLayoutManager(this, 2)
        binding.bottleRecycler.adapter = adapter
    }

    private fun setupColorFilters() {
        val filters: List<Triple<String, String, Int?>> =
            listOf(Triple("", "Tous", null)) + WineColor.entries.map {
                Triple(it.apiValue, it.labelFr, it.colorHex)
            }

        binding.colorFilterContainer.removeAllViews()
        filterPills.clear()

        filters.forEach { (key, label, dotColor) ->
            val (pill, textView) = createPill(label, dotColor) {
                selectedColor = key
                updateFilterStyles()
                loadBottles()
            }
            filterPills[key] = pill to textView
            binding.colorFilterContainer.addView(pill)
        }
        updateFilterStyles()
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
            setPadding(dp(14), 0, dp(14), 0)
            layoutParams = LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.WRAP_CONTENT,
                dp(40)
            ).apply {
                marginEnd = dp(8)
            }
            setOnClickListener { onClick() }
        }

        if (dotColor != null) {
            val dot = View(this).apply {
                layoutParams = LinearLayout.LayoutParams(dp(8), dp(8)).apply {
                    marginEnd = dp(7)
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
            textSize = 14f
            typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
        }
        pill.addView(tv)
        return pill to tv
    }

    private fun stylePill(pill: LinearLayout, tv: TextView, active: Boolean) {
        pill.background = GradientDrawable().apply {
            cornerRadius = dp(20).toFloat()
            if (active) {
                setColor(0xFFA8294A.toInt())
                setStroke(dp(1), 0xFFD44E70.toInt())
            } else {
                setColor(0xFF1C1519.toInt())
                setStroke(dp(1), 0xFF32262D.toInt())
            }
        }
        tv.setTextColor(if (active) Color.WHITE else 0xFFC5B4BD.toInt())
    }

    private fun updateFilterStyles() {
        filterPills.forEach { (key, pair) ->
            stylePill(pair.first, pair.second, key == selectedColor)
        }
    }

    private fun setupActions() {
        binding.addBtn.setOnClickListener { startQrScanSession("add") }
        binding.removeBtn.setOnClickListener { startQrScanSession("remove") }
        binding.settingsBtn.setOnClickListener { openSettingsDialog() }
        binding.refreshBtn.setOnClickListener { loadBottles() }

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
                    inStockOnly = !prefs.showEmptyBottles
                )
            }.onSuccess { res ->
                binding.errorBanner.visibility = View.GONE
                val bottleWord = if (res.totalBottles > 1) "bouteilles" else "bouteille"
                val refWord = if (res.totalRefs > 1) "références" else "référence"
                binding.statsText.text = "${res.totalBottles} $bottleWord  •  ${res.totalRefs} $refWord"
                adapter.submitList(res.bottles)
                binding.emptyContainer.visibility = if (res.bottles.isEmpty()) View.VISIBLE else View.GONE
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

    private fun showRoundedDialog(view: View, widthRatio: Double? = null): AlertDialog {
        val dialog = AlertDialog.Builder(this)
            .setView(view)
            .setCancelable(true)
            .create()
        dialog.setOnDismissListener { enableImmersiveMode() }
        dialog.show()
        dialog.window?.apply {
            setBackgroundDrawable(ColorDrawable(Color.TRANSPARENT))
            if (widthRatio != null) {
                setLayout(
                    (resources.displayMetrics.widthPixels * widthRatio).toInt(),
                    WindowManager.LayoutParams.WRAP_CONTENT
                )
            }
        }
        return dialog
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
            qrBinding.qrImage.setImageBitmap(QrCodeGenerator.generate(session.scanUrl, 360))

            val dialog = showRoundedDialog(qrBinding.root)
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
            val dialog = showRoundedDialog(picker.root)
            picker.pickerCancelBtn.setOnClickListener { dialog.dismiss() }

            list.forEach { bottle ->
                val wineColor = WineColor.fromApi(bottle.color)
                val row = LinearLayout(this@MainActivity).apply {
                    orientation = LinearLayout.HORIZONTAL
                    gravity = Gravity.CENTER_VERTICAL
                    isClickable = true
                    isFocusable = true
                    setBackgroundResource(R.drawable.bg_card)
                    setPadding(dp(14), dp(12), dp(14), dp(12))
                    layoutParams = LinearLayout.LayoutParams(
                        LinearLayout.LayoutParams.MATCH_PARENT,
                        LinearLayout.LayoutParams.WRAP_CONTENT
                    ).apply { bottomMargin = dp(8) }
                }

                val dot = View(this@MainActivity).apply {
                    layoutParams = LinearLayout.LayoutParams(dp(10), dp(10)).apply { marginEnd = dp(12) }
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
                    textSize = 16f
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
                    textSize = 13f
                }
                info.addView(nameTv)
                info.addView(subTv)

                val stockBadge = TextView(this@MainActivity).apply {
                    text = "−1  (${bottle.quantity})"
                    setTextColor(Color.WHITE)
                    textSize = 14f
                    typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
                    setBackgroundResource(R.drawable.bg_btn_remove)
                    setPadding(dp(14), dp(8), dp(14), dp(8))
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

        val dialog = showRoundedDialog(form.root, widthRatio = 0.84)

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
                AlertDialog.Builder(this)
                    .setTitle("Supprimer cette fiche ?")
                    .setMessage("Supprimer définitivement « ${existing!!.effectiveName} » ?")
                    .setPositiveButton("Supprimer") { _, _ ->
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
                    .setNegativeButton("Annuler", null)
                    .show()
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

        val dialog = showRoundedDialog(form.root)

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

        form.settingsCancelBtn.setOnClickListener { dialog.dismiss() }
        form.settingsSaveBtn.setOnClickListener {
            val url = form.serverUrlInput.text?.toString()?.trim().orEmpty()
            if (url.isNotEmpty()) {
                prefs.baseUrl = url
            }
            prefs.showEmptyBottles = form.showEmptyCheck.isChecked
            dialog.dismiss()
            refreshScreenState()
        }
    }

    private fun dp(value: Int): Int = (value * resources.displayMetrics.density).roundToInt()

    private fun toast(msg: String) {
        Toast.makeText(this, msg, Toast.LENGTH_SHORT).show()
    }
}
