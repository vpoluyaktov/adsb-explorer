<script setup>
import { nextTick, ref } from 'vue';
import { LAYERS, STALE_MAP_DAYS } from '../radar/features.js';
import {
  AREAS, EMERGENCIES, LAYER_TEXT, MARKS, PARTS, SAMPLE, STATUS_SAMPLE, STATUS_TEXT, SYMBOLS, TAG_FORMS,
} from '../radar/legend.js';
import {
  drawArea, drawLabel, drawLarge, drawMark, drawPast, drawSmall, drawSymbolOnly,
} from '../radar/samples.js';
import { COLORS } from '../radar/draw.js';
import { statusLines } from '../radar/status.js';
import { DIM_AFTER_S } from '../radar/tags.js';
import LegendSample from './LegendSample.vue';
import { sourceOf } from '../online.js';

defineProps({
  // The online service, whose name is given.
  source: { type: Object, default: () => sourceOf() },
  // The phone layout, where Settings holds what the desktop has as buttons.
  compact: { type: Boolean, default: false },
  online: { type: Boolean, default: false },
});
const emit = defineEmits(['closed']);
const dialog = ref();
// The content is built when first asked for.
const shown = ref(false);

async function open() {
  shown.value = true;
  await nextTick();
  dialog.value.showModal();
  dialog.value.scrollTop = 0;
}

function closed() {
  shown.value = false;
  emit('closed');
}

const symbolItem = (symbol) => ({
  hex: 'a00000', squawk: { '*': '4521', V: '1200' }[symbol],
});
const status = statusLines(STATUS_SAMPLE);
const emergencyItem = ({ emergency, squawk }) => ({ ...SAMPLE, emergency, squawk });

defineExpose({ open });
</script>

<template>
  <dialog ref="dialog" class="legend" aria-labelledby="legend-title" @close="closed"
    @click.self="dialog.close()">
    <template v-if="shown">
      <header>
        <h2 id="legend-title">How to read the radar</h2>
        <button type="button" autofocus aria-label="Close legend" @click="dialog.close()">✕</button>
      </header>
      <div class="legend-body">
        <section>
          <h3>Reading one airplane</h3>
          <LegendSample class="sample-big" :draw="drawLarge" :width="288" :height="190"
            label="An example airplane: SWA1234, 112 25, with numbered parts" />
          <ol>
            <li v-for="([part, text], i) in PARTS" :key="part">
              <span class="legend-number">{{ i + 1 }}</span><span>{{ text }}</span>
            </li>
          </ol>
          <p>You may also see:</p>
          <ul>
            <li v-for="form in TAG_FORMS" :key="form.text">
              <LegendSample class="sample-small" :draw="drawSmall({ item: form.item, near: form.near })" />
              <span>{{ form.text }}</span>
            </li>
          </ul>
        </section>

        <section>
          <h3>Symbols: where the airplane is</h3>
          <ul>
            <li v-for="{ symbol, text } in SYMBOLS" :key="symbol">
              <LegendSample class="sample-small"
                :draw="drawSymbolOnly(symbolItem(symbol), symbol === 'square')" />
              <span>{{ text }}</span>
            </li>
            <li>
              <LegendSample class="sample-small" :draw="drawSmall({ item: SAMPLE, dim: true })" />
              <span>Faded: no position for over {{ DIM_AFTER_S }} seconds, so it may have moved on.</span>
            </li>
          </ul>
        </section>

        <section>
          <h3>Colors</h3>
          <p>A red airplane also blinks softly.</p>
          <ul>
            <li>
              <LegendSample class="sample-small" :draw="drawSmall({ item: SAMPLE })" />
              <span>Green: an airplane in the air or on the ground, nothing special.</span>
            </li>
            <li>
              <LegendSample class="sample-small"
                :draw="drawSmall({ item: SAMPLE, selected: true, color: COLORS.selected })" />
              <span>White: the one you selected.</span>
            </li>
            <li v-if="online">
              <LegendSample class="sample-small" :draw="drawSmall({ item: SAMPLE, bold: false })" />
              <span>Thinner: online, from {{ source.name }}, not received by your antenna.
                <small v-if="source.paper" class="cite">{{ source.paper }}</small></span>
            </li>
            <li v-for="item in EMERGENCIES" :key="item.emergency">
              <LegendSample class="sample-small"
                :draw="drawSmall({ item: emergencyItem(item), emergency: true, color: COLORS.emergency })" />
              <span>Red, {{ item.text }}</span>
            </li>
          </ul>
        </section>

        <section>
          <h3>Top left corner</h3>
          <ul>
            <li v-for="{ key, text } in status" :key="key">
              <span class="radar-block radar-chip sample-small">{{ text }}</span>
              <span>{{ STATUS_TEXT[key] }}</span>
            </li>
          </ul>
        </section>

        <section>
          <h3>Map lines</h3>
          <ul>
            <li v-for="area in AREAS" :key="area.name">
              <LegendSample class="sample-small" :draw="drawArea(area.kinds[0])" />
              <span><strong>{{ area.name }}.</strong> {{ area.text }}</span>
            </li>
            <li>
              <LegendSample class="sample-small" :draw="drawLabel('100/30')" label="100/30" />
              <span>Inside class B or C: the airspace runs from 3,000 ft (30) up to 10,000 ft (100).
                SFC means from the ground, UNL no upper limit, <span class="nowrap">---</span> not known.</span>
            </li>
            <li v-for="{ mark, text } in MARKS" :key="mark">
              <LegendSample class="sample-small" :draw="drawMark(mark)" />
              <span>{{ text }}</span>
            </li>
            <li>
              <LegendSample class="sample-small" :draw="drawLabel('090')" label="090" />
              <span>Numbers around the edge are compass headings in degrees: 360 is north, 090 east.
                MAG means measured from magnetic north, TRUE from true north.</span>
            </li>
            <li>
              <LegendSample class="sample-small" :draw="drawPast" />
              <span>Looking at a past flight: its path, from the hollow dot to the filled one.</span>
            </li>
          </ul>
          <p>Switch map parts on and off with <strong>Layers</strong>{{ compact ? ' in Settings' : '' }}. Some names, small airports and
            fixes appear only when zoomed in.</p>
          <ul>
            <li v-for="[key, name, on] in LAYERS" :key="key">
              <span><strong>{{ name }}</strong> ({{ on ? 'on' : 'off' }} at first): {{ LAYER_TEXT[key] }}</span>
            </li>
          </ul>
        </section>

        <section>
          <h3>{{ compact ? 'Buttons and Settings' : 'Buttons' }}</h3>
          <ul>
            <li v-if="compact"><span><strong>View</strong> changes between 2D, 3D, Radar and Raw.
              The sliders button next to it opens Settings, with what follows.</span></li>
            <li><span><strong>{{ compact ? 'Range' : '− nm +' }}</strong>: the range, how far from the middle you see. Pinch or
              scroll does the same, dragging moves the map, and a tap on an airplane selects it.</span></li>
            <li><span><strong>{{ compact ? 'The round target button' : 'Reset view' }}</strong>: back to your
              antenna.{{ compact ? ' It shows only after you moved or zoomed.' : '' }}</span></li>
            <li><span><strong>{{ compact ? 'Altitude filter' : 'Filter' }}</strong>: show only an altitude band, in hundreds of feet (50 is
              5,000 ft). The selected airplane, emergencies and unknown altitudes stay.</span></li>
            <li><span><strong>{{ compact ? 'Direction line' : 'Line' }}</strong>: the white line shows 1 minute ahead, 2 minutes, or nothing.</span></li>
          </ul>
          <p>At the bottom: the age of the map data. It turns amber when older than
            {{ STALE_MAP_DAYS }} days.</p>
        </section>

        <section>
          <h3>What you do not see</h3>
          <p>{{ online ? 'Apart from the online ones, only' : 'Only' }} airplanes your antenna receives are here. Those without a working transponder, or
            out of reach, are missing. This is not for navigation.</p>
        </section>
      </div>
    </template>
  </dialog>
</template>
