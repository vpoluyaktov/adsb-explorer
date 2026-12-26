<script setup>
defineProps({
  on: { type: Boolean, required: true },
  // Why there are no online aircraft, if something is in the way.
  note: { type: String, default: '' },
  // The calls left, shown while nothing is in the way. It changes with every answer, so
  // unlike the note it is not announced.
  quota: { type: String, default: '' },
});
defineEmits(['change']);
</script>

<template>
  <label class="panel-row online-row">
    <span>Online aircraft</span>
    <input type="checkbox" role="switch" class="switch" aria-label="Online aircraft"
      :checked="on" :aria-checked="on" @change="$emit('change', $event.target.checked)">
    <small v-if="on && note" role="status">{{ note }}</small>
    <small v-else-if="on && quota" class="quota">{{ quota }}</small>
  </label>
</template>
