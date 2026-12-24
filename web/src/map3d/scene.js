// The MapLibre map of the 3D view. Loaded only when 3D is first opened.
import { Map as MapLibreMap, Marker, setWorkerUrl } from 'maplibre-gl';
import workerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?worker&url';
import 'maplibre-gl/dist/maplibre-gl.css';

import { fitRadiusNm, hasPosition } from '../lib.js';
import { createAircraftLayer } from './layer.js';
import {
  RING_RADII_NM, circlePoints, fitCamera, heightMeters, makeFrame, worldOffset,
} from './math.js';

const PITCH = 60;
// Without a record: Leaflet's zoom 8 in MapLibre's 512 px tiles.
const DEFAULT_ZOOM = 7;
const MAX_ZOOM = 12;
// Room in pixels for models and labels around the outermost points, and for the
// legend above and the controls below.
const MARGIN = { side: 30, top: 56, bottom: 88 };

setWorkerUrl(workerUrl);

function style(dark) {
  // Swapping the brightness limits inverts the tiles, as the 2D map does in dark mode.
  const paint = dark ? {
    'raster-brightness-min': 0.9, 'raster-brightness-max': 0.08, 'raster-hue-rotate': 180,
  } : {};
  return {
    version: 8,
    sources: {
      osm: {
        type: 'raster',
        tiles: ['https://tile.openstreetmap.org/{z}/{x}/{y}.png'],
        tileSize: 256,
        maxzoom: 19,
        attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors',
      },
      rings: { type: 'geojson', data: { type: 'FeatureCollection', features: [] } },
    },
    layers: [
      { id: 'background', type: 'background', paint: { 'background-color': dark ? '#100e22' : '#e8e6f5' } },
      { id: 'osm', type: 'raster', source: 'osm', paint },
      {
        id: 'rings',
        type: 'line',
        source: 'rings',
        paint: { 'line-color': '#8b5cf6', 'line-width': 1.5, 'line-dasharray': [3, 3] },
      },
    ],
  };
}

export function createScene({
  container, labels, onSelect, onFail,
}) {
  const map = new MapLibreMap({
    container,
    style: style(window.matchMedia('(prefers-color-scheme: dark)').matches),
    center: [0, 0],
    zoom: 1,
    pitch: PITCH,
    maxPitch: 75,
    attributionControl: { compact: false },
    canvasContextAttributes: { antialias: true },
  });

  let state;
  let layer;
  let markers = [];
  let ringsKey = '';
  let frameKey = '';
  let userMoved = false;
  let styled = false;
  let destroyed = false;

  function updateRings() {
    const receiver = state.view.receiver;
    const key = receiver ? `${receiver.lat},${receiver.lon}` : '';
    if (key === ringsKey) return;
    ringsKey = key;
    markers.forEach((marker) => marker.remove());
    markers = [];
    const rings = receiver ? RING_RADII_NM.map((radius) => ({
      radius, points: circlePoints(receiver, radius),
    })) : [];
    map.getSource('rings').setData({
      type: 'FeatureCollection',
      features: rings.map(({ points }) => ({
        type: 'Feature', properties: {}, geometry: { type: 'LineString', coordinates: points },
      })),
    });
    const addMarker = (className, text, at) => {
      const element = document.createElement('div');
      element.className = className;
      element.textContent = text;
      markers.push(new Marker({ element }).setLngLat(at).addTo(map));
      return element;
    };
    if (!receiver) return;
    addMarker('receiver3d', '', [receiver.lon, receiver.lat]);
    for (const { radius, points } of rings) {
      addMarker('ring-label', `${radius} nm`, points[0]).dataset.radius = radius;
    }
    showRingLabels();
  }

  // No labels for rings too small to hold them, or out towards the horizon.
  function showRingLabels() {
    const receiver = state?.view.receiver;
    if (!receiver) return;
    const center = map.project([receiver.lon, receiver.lat]);
    for (const marker of markers) {
      const element = marker.getElement();
      if (!element.dataset.radius) continue;
      const at = map.project(marker.getLngLat());
      const small = Math.hypot(at.x - center.x, at.y - center.y) < 22;
      const distant = at.y < container.clientHeight * 0.12;
      element.style.display = small || distant ? 'none' : '';
    }
  }

  // Frames the 2D map's radius and every aircraft at its drawn height.
  function frameView(force = false) {
    if (!state || (userMoved && !force)) return;
    const { receiver, aircraft } = state.view;
    const positions = aircraft.filter(hasPosition);
    if (!receiver && !positions.length) return;
    const radius = receiver ? fitRadiusNm(state.farthestNm) : undefined;
    const { clientWidth: width, clientHeight: height } = container;
    // Without a location the first aircraft frame the view once.
    const key = receiver
      ? [receiver.lat, receiver.lon, radius, state.covered, width, height].join() : 'aircraft';
    if (!width || !height || (key === frameKey && !force)) return;
    frameKey = key;

    const center = receiver || {
      lat: positions.reduce((sum, a) => sum + a.lat, 0) / positions.length,
      lon: positions.reduce((sum, a) => sum + a.lon, 0) / positions.length,
    };
    const points = positions.map((a) => worldOffset(center, a.lon, a.lat,
      heightMeters(a.altitude, a.on_ground, state.exaggeration)));
    if (radius) {
      points.push(...circlePoints(center, radius, 36)
        .map(([lon, lat]) => worldOffset(center, lon, lat)));
    }
    const box = {
      left: MARGIN.side,
      right: width - MARGIN.side,
      top: MARGIN.top,
      bottom: Math.max(MARGIN.top + 80, height - state.covered - MARGIN.bottom),
    };
    const fit = fitCamera(points, {
      pitch: PITCH, fov: map.getVerticalFieldOfView(), width, height, box,
    });
    // Padding moves the center on screen, so height above it has room.
    const shift = 2 * fit.anchorY - height;
    map.jumpTo({
      center: [center.lon, center.lat],
      zoom: Math.min(fit.zoom, radius ? MAX_ZOOM : DEFAULT_ZOOM),
      pitch: PITCH,
      bearing: 0,
      padding: {
        top: Math.max(0, shift), bottom: Math.max(0, -shift), left: 0, right: 0,
      },
    });
    showRingLabels();
  }

  function apply() {
    if (!styled || !state) return;
    updateRings();
    frameView();
    if (!layer) {
      // The local origin waits until there is something nearby to put it at.
      const origin = state.view.receiver || state.view.aircraft.find(hasPosition);
      if (!origin) return;
      layer = createAircraftLayer({
        frame: makeFrame(origin.lon, origin.lat),
        labels,
        reducedMotion: window.matchMedia('(prefers-reduced-motion: reduce)').matches,
      });
      layer.update(state);
      map.addLayer(layer);
    } else {
      layer.update(state);
    }
  }

  map.on('style.load', () => {
    styled = true;
    apply();
  });
  // Only movements that come from the user carry the original event.
  map.on('movestart', (event) => { if (event.originalEvent) userMoved = true; });
  map.on('moveend', showRingLabels);
  map.on('resize', () => frameView());
  map.on('click', (event) => {
    const hex = layer?.pick(event.point);
    if (hex) onSelect(hex);
  });
  map.on('error', (event) => console.warn('3D map:', event.error));
  map.on('webglcontextlost', () => { if (!destroyed) onFail('The 3D view lost its graphics context.'); });
  const visible = () => { if (!document.hidden) map.triggerRepaint(); };
  document.addEventListener('visibilitychange', visible);

  return {
    update(next) {
      const rescaled = state && next.exaggeration !== state.exaggeration;
      state = next;
      apply();
      // New heights need new framing, even after the user has moved the camera.
      if (rescaled && styled) frameView(true);
    },
    reset() {
      userMoved = false;
      map.jumpTo({ pitch: PITCH, bearing: 0 });
      frameView(true);
    },
    destroy() {
      destroyed = true;
      document.removeEventListener('visibilitychange', visible);
      layer?.dispose();
      map.remove();
    },
  };
}
