<script setup>
defineProps({
  on: { type: Boolean, required: true },
  // Why there are no online aircraft, if something is in the way.
  note: { type: String, default: '' },
});
defineEmits(['change']);
</script>

<template>
  <label class="panel-row online-row">
    <span>Online aircraft<small v-if="on && note" role="status">{{ note }}</small></span>
    <input type="checkbox" role="switch" class="switch" :checked="on" :aria-checked="on"
      @change="$emit('change', $event.target.checked)">
  </label>
</template>
