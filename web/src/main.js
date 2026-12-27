import 'leaflet/dist/leaflet.css';
import { createApp } from 'vue';
import App from './App.vue';
import { watchModality } from './modality.js';
import './style.css';

watchModality(window, document.documentElement);
createApp(App).mount('#app');
