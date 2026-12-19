package com.caveavin.app.ui

import android.graphics.drawable.GradientDrawable
import android.view.LayoutInflater
import android.view.View
import android.view.ViewGroup
import androidx.recyclerview.widget.DiffUtil
import androidx.recyclerview.widget.ListAdapter
import androidx.recyclerview.widget.RecyclerView
import com.caveavin.app.data.Bottle
import com.caveavin.app.data.WineColor
import com.caveavin.app.databinding.ItemBottleBinding
import java.util.Calendar

class BottleAdapter(
    private val onClick: (Bottle) -> Unit,
    private val onAdjust: (Bottle, Int) -> Unit
) : ListAdapter<Bottle, BottleAdapter.Holder>(Diff) {

    private val currentYear = Calendar.getInstance().get(Calendar.YEAR)

    override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): Holder {
        val binding = ItemBottleBinding.inflate(LayoutInflater.from(parent.context), parent, false)
        return Holder(binding)
    }

    override fun onBindViewHolder(holder: Holder, position: Int) {
        holder.bind(getItem(position))
    }

    inner class Holder(private val binding: ItemBottleBinding) : RecyclerView.ViewHolder(binding.root) {
        fun bind(bottle: Bottle) {
            val wineColor = WineColor.fromApi(bottle.color)

            // Crisp colored dot inside the color pill
            binding.colorDot.background = GradientDrawable().apply {
                shape = GradientDrawable.OVAL
                setColor(wineColor.colorHex)
            }
            binding.colorLabel.text = wineColor.labelFr

            // Vintage pill
            if (bottle.vintage != null) {
                binding.vintageBadge.visibility = View.VISIBLE
                binding.vintageBadge.text = bottle.vintage.toString()
            } else {
                binding.vintageBadge.visibility = View.GONE
            }

            // Title & subtitle
            binding.bottleName.text = bottle.effectiveName
            val subParts = buildList {
                if (bottle.producer.isNotBlank()) add(bottle.producer)
                if (bottle.region.isNotBlank()) add(bottle.region)
            }
            if (subParts.isEmpty()) {
                binding.bottleSubtitle.visibility = View.GONE
            } else {
                binding.bottleSubtitle.visibility = View.VISIBLE
                binding.bottleSubtitle.text = subParts.joinToString(" • ")
            }

            // Metadata pills (location, giftedBy, apogée)
            var hasMeta = false
            if (bottle.location.isNotBlank()) {
                binding.locationPill.visibility = View.VISIBLE
                binding.locationText.text = bottle.location
                hasMeta = true
            } else {
                binding.locationPill.visibility = View.GONE
            }

            if (bottle.giftedBy.isNotBlank()) {
                binding.giftedPill.visibility = View.VISIBLE
                binding.giftedText.text = bottle.giftedBy
                hasMeta = true
            } else {
                binding.giftedPill.visibility = View.GONE
            }

            if (bottle.drinkFrom != null || bottle.drinkUntil != null) {
                val from = bottle.drinkFrom?.toString() ?: "…"
                val until = bottle.drinkUntil?.toString() ?: "…"
                val readyNow = (bottle.drinkFrom == null || currentYear >= bottle.drinkFrom) &&
                    (bottle.drinkUntil == null || currentYear <= bottle.drinkUntil)
                binding.apogeePill.visibility = View.VISIBLE
                binding.apogeePill.text = if (readyNow) "À boire • $from–$until" else "$from–$until"
                binding.apogeePill.setTextColor(if (readyNow) 0xFF7BE0A3.toInt() else 0xFFB8A6AF.toInt())
                hasMeta = true
            } else {
                binding.apogeePill.visibility = View.GONE
            }

            binding.metaRow.visibility = if (hasMeta) View.VISIBLE else View.GONE

            // Stepper
            binding.qtyText.text = bottle.quantity.toString()
            binding.root.alpha = if (bottle.quantity > 0) 1.0f else 0.52f
            binding.minusBtn.isEnabled = bottle.quantity > 0
            binding.minusBtn.alpha = if (bottle.quantity > 0) 1.0f else 0.35f

            binding.root.setOnClickListener { onClick(bottle) }
            binding.minusBtn.setOnClickListener { onAdjust(bottle, -1) }
            binding.plusBtn.setOnClickListener { onAdjust(bottle, +1) }
        }
    }

    private object Diff : DiffUtil.ItemCallback<Bottle>() {
        override fun areItemsTheSame(oldItem: Bottle, newItem: Bottle): Boolean = oldItem.id == newItem.id
        override fun areContentsTheSame(oldItem: Bottle, newItem: Bottle): Boolean = oldItem == newItem
    }
}
