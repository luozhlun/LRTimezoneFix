<script>
const strokes = {
  folder: 'M3 6a2 2 0 0 1 2-2h5l2.5 3H19a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2zM3 10h18',
  photo: 'M5 3.5h14a2 2 0 0 1 2 2v13a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-13a2 2 0 0 1 2-2zM3 17l5-5 4 4 5-6 4 4M10.2 8a1.7 1.7 0 1 1-3.4 0 1.7 1.7 0 0 1 3.4 0z',
  help: 'M21.5 12a9.5 9.5 0 1 1-19 0 9.5 9.5 0 0 1 19 0zM9 9a3.05 2.85 0 1 1 4.8 2.25c-1.2.8-1.8 1.2-1.8 2.75M12 17h.01',
  clock: 'M21.5 12a9.5 9.5 0 1 1-19 0 9.5 9.5 0 0 1 19 0zM12 6.5V12l4 2.5',
  pin: 'M20 10c0 5.5-8 12-8 12S4 15.5 4 10a8 8 0 1 1 16 0zM15 10a3 3 0 1 1-6 0 3 3 0 0 1 6 0z',
  shield: 'M12 2 3.5 5.5V11c0 5.5 3.5 8.5 8.5 11 5-2.5 8.5-5.5 8.5-11V5.5zM8 12l2.5 2.5L16 9',
  refresh: 'M20 4v6h-6M4 20v-6h6M5 8a8 8 0 0 1 13-1l2 3M4 14l2 3a8 8 0 0 0 13-1',
  plus: 'M12 5v14M5 12h14',
  search: 'M18 10.5a7.5 7.5 0 1 1-15 0 7.5 7.5 0 0 1 15 0zM16 16l5 5',
  check: 'M21.5 12a9.5 9.5 0 1 1-19 0 9.5 9.5 0 0 1 19 0zM7.5 12l3 3 6-6',
  close: 'm6 6 12 12M18 6 6 18',
  arrow: 'M4 12h16m-6-6 6 6-6 6',
  prev: 'm14.5 5-7 7 7 7',
  next: 'm9.5 5 7 7-7 7',
  down: 'm5 9 7 7 7-7',
  reveal: 'M14 4h6v6m0-6-10 10M10 4H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-4',
  warning: 'm10.25 4-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.75-3l-8-14a2 2 0 0 0-3.5 0zM12 9v5m0 3h.01',
  filter: 'M3 7h4m4 0h10M3 17h10m4 0h4M11 7a2 2 0 1 1-4 0 2 2 0 0 1 4 0zM17 17a2 2 0 1 1-4 0 2 2 0 0 1 4 0z',
  backup: 'M3 11a9 9 0 1 1 2 7M3 5v6h6M12 7.5V12l3.5 2.5',
};
</script>

<script setup>
defineProps({ name: String, size: { type: Number, default: 18 } });
</script>

<template>
  <svg :width="size" :height="size" viewBox="0 0 24 24" fill="none" stroke="currentColor"
       stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path :d="strokes[name]" />
  </svg>
</template>
