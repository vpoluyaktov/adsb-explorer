// The MapLibre map of the 3D view. Loaded only when 3D is first opened.
import {
  AttributionControl, Map as MapLibreMap, Marker, setWorkerUrl,
} from 'maplibre-gl';
import workerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?worker&url';
import 'maplibre-gl/dist/maplibre-gl.css';

import { gridColors, gridLines } from '../grid.js';
import { fitRadiusNm, hasPosition } from '../lib.js';
import { creditHtml } from '../online.js';
import {
  forgetView, loadView, onLeave, saveView,
} from '../prefs.js';
import { createAircraftLayer } from './layer.js';
import {
  RING_RADII_NM, aircraftScale, circlePoints, fitCamera, heightMeters, makeFrame, worldOffset,
} from './math.js';

const PITCH = 60;
// Without a record: Leaflet's zoom 8 in MapLibre's 512 px tiles.
const DEFAULT_ZOOM = 7;
const MAX_ZOOM = 12;
// A past flight heard at one place only, as close as the 2D map shows it.
const POINT_ZOOM = 9;
// Room in pixels for models and labels around the outermost points, and for the
// screen edge above and the controls below.
const MARGIN = { side: 30, top: 30, bottom: 88 };

setWorkerUrl(workerUrl);

function streetSource() {
  return {
    type: 'raster',
    tiles: ['https://tile.openstreetmap.org/{z}/{x}/{y}.png'],
    tileSize: 256,
    maxzoom: 19,
    attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors',
  };
}

function streetLayer(dark) {
  // Swapping the brightness limits inverts the tiles, as the 2D map does in dark mode.
  const paint = dark ? {
    'raster-brightness-min': 0.9, 'raster-brightness-max': 0.08, 'raster-hue-rotate': 180,
  } : {};
  return { id: 'osm', type: 'raster', source: 'osm', paint };
}

// The sky above the horizon; its horizon color also hazes the far edge of the ground.
const SKY = {
  light: { top: '#78b9f3', horizon: '#dcecfa' },
  dark: { top: '#0b1224', horizon: '#2b3a55' },
};

// MapLibre takes no CSS variables, so they are read from the style sheet.
function themeColor(name) {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim();
}

// Starts without the street map, so that nothing is requested when it is switched off.
function style(dark) {
  const empty = { type: 'geojson', data: { type: 'FeatureCollection', features: [] } };
  return {
    version: 8,
    sources: { grid: empty, rings: empty },
    layers: [
      { id: 'background', type: 'background', paint: { 'background-color': gridColors(dark).background } },
      {
        id: 'grid', type: 'line', source: 'grid', paint: { 'line-color': gridColors(dark).line, 'line-width': 1 },
      },
      {
        id: 'rings',
        type: 'line',
        source: 'rings',
        paint: { 'line-color': themeColor('--ring'), 'line-width': 1.5, 'line-dasharray': [3, 3] },
      },
    ],
  };
}

export function createScene({
  container, labels, onSelect, onFail, onMoved,
}) {
  const dark = window.matchMedia('(prefers-color-scheme: dark)').matches;
  const map = new MapLibreMap({
    container,
    style: style(dark),
    center: [0, 0],
    zoom: 1,
    pitch: PITCH,
    maxPitch: 75,
    // Added below, so that its credits can change.
    attributionControl: false,
    canvasContextAttributes: { antialias: true },
  });

  let attribution = new AttributionControl({ compact: false });
  map.addControl(attribution);
  let credited;
  // The control takes extra credits only when it is made.
  function applyCredit() {
    const wanted = state.credit ? creditHtml(state.source) : undefined;
    if (wanted === credited) return;
    credited = wanted;
    map.removeControl(attribution);
    attribution = new AttributionControl({
      compact: false, customAttribution: credited,
    });
    map.addControl(attribution);
  }

  let state;
  let layer;
  // The device's own ratio unless capped.
  let pixelRatio = null;
  let markers = [];
  let ringsKey = '';
  let gridKey = '';
  let frameKey = '';
  let userMoved = false;
  const setMoved = (value) => {
    userMoved = value;
    onMoved(value);
  };
  let styled = false;
  let destroyed = false;
  // The live camera, to return to after a past flight.
  let liveCamera;
  let shownFlight;
  // Whether the user's latest movement still has to be saved.
  let unsaved = false;

  const onFlight = () => shownFlight !== undefined || Boolean(state?.flight);

  // Only the user's own view of the live map is remembered.
  function remember() {
    if (!unsaved || onFlight()) return;
    unsaved = false;
    const { lat, lng } = map.getCenter().wrap();
    const { top, bottom } = map.getPadding();
    saveView('3d', {
      lat, lon: lng, zoom: map.getZoom(), pitch: map.getPitch(), bearing: map.getBearing(), shift: top - bottom,
    });
  }

  function userMove() {
    setMoved(true);
    if (!onFlight() && !state?.view.replay) unsaved = true;
  }

  function restore() {
    const saved = loadView('3d');
    if (!saved) return;
    const most = container.clientHeight * 0.9;
    const shift = Math.max(-most, Math.min(most, saved.shift));
    map.jumpTo({
      center: [saved.lon, saved.lat],
      zoom: saved.zoom,
      pitch: saved.pitch,
      bearing: saved.bearing,
      padding: {
        top: Math.max(0, shift), bottom: Math.max(0, -shift), left: 0, right: 0,
      },
    });
    setMoved(true);
  }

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

  // No labels for rings too small to hold them, or up by the horizon.
  function showRingLabels() {
    const receiver = state?.view.receiver;
    if (!receiver) return;
    const center = map.project([receiver.lon, receiver.lat]);
    // Clear of the sky and of the haze below it.
    const horizon = layer ? layer.horizon(container.clientHeight) + container.clientHeight * 0.07 : 0;
    for (const marker of markers) {
      const element = marker.getElement();
      if (!element.dataset.radius) continue;
      const at = map.project(marker.getLngLat());
      const small = Math.hypot(at.x - center.x, at.y - center.y) < 22;
      element.style.display = small || at.y < horizon ? 'none' : '';
    }
  }

  function maxZoom(radius, flight) {
    if (flight) return flight.points.length > 1 ? MAX_ZOOM : POINT_ZOOM;
    return radius ? MAX_ZOOM : DEFAULT_ZOOM;
  }

  // Frames the 2D map's radius and every aircraft at its drawn height.
  function frameView(force = false) {
    if (!state || (userMoved && !force)) return;
    const { flight } = state;
    // A past flight is framed on its own; without a track the camera stays.
    const receiver = flight ? undefined : state.view.receiver;
    const positions = flight
      ? flight.points.map((p) => ({ lat: p.lat, lon: p.lon, altitude: p.alt }))
      : state.view.aircraft.filter(hasPosition);
    if (!receiver && !positions.length) return;
    const radius = receiver ? fitRadiusNm(state.farthestNm) : undefined;
    const { clientWidth: width, clientHeight: height } = container;
    // Without a location the first aircraft frame the view once.
    let key = receiver
      ? [receiver.lat, receiver.lon, radius, state.covered, width, height].join() : 'aircraft';
    if (flight) key = ['flight', flight.id, state.covered, width, height].join();
    if (!width || !height || (key === frameKey && !force)) return;
    frameKey = key;

    // The middle of a track, however its points are spread along it.
    const middle = (name) => (flight
      ? (positions.reduce((low, a) => Math.min(low, a[name]), Infinity)
        + positions.reduce((high, a) => Math.max(high, a[name]), -Infinity)) / 2
      : positions.reduce((sum, a) => sum + a[name], 0) / positions.length);
    const center = receiver || { lat: middle('lat'), lon: middle('lon') };
    const points = positions.map((a) => worldOffset(center, a.lon, a.lat,
      heightMeters(a.altitude, a.on_ground, state.exaggeration)));
    if (radius) {
      points.push(...circlePoints(center, radius, 36)
        .map(([lon, lat]) => worldOffset(center, lon, lat)));
    }
    // More room at the edges for the larger aircraft of a large map.
    const scale = aircraftScale(width, height);
    const box = {
      left: MARGIN.side * scale,
      // The end labels of a past flight stand to the right of their points.
      right: width - (flight ? 115 : MARGIN.side) * scale,
      top: MARGIN.top * scale,
      bottom: Math.max(MARGIN.top + 80, height - state.covered - MARGIN.bottom),
    };
    jumpToFit(center, points, box, maxZoom(radius, flight));
  }

  function jumpToFit(center, points, box, cap) {
    const { clientWidth: width, clientHeight: height } = container;
    const fit = fitCamera(points, {
      pitch: PITCH, fov: map.getVerticalFieldOfView(), width, height, box,
    });
    // Padding moves the center on screen, so height above it has room.
    const shift = 2 * fit.anchorY - height;
    map.jumpTo({
      center: [center.lon, center.lat],
      zoom: Math.min(fit.zoom, cap),
      pitch: PITCH,
      bearing: 0,
      padding: {
        top: Math.max(0, shift), bottom: Math.max(0, -shift), left: 0, right: 0,
      },
    });
    showRingLabels();
  }

  function updateGrid() {
    if (!styled || state?.tiles !== false) return;
    const { lng, lat } = map.getCenter();
    const { key, lines } = gridLines({ lon: lng, lat }, map.getZoom());
    if (key === gridKey) return;
    gridKey = key;
    map.getSource('grid').setData({
      type: 'Feature', properties: {}, geometry: { type: 'MultiLineString', coordinates: lines },
    });
  }

  // The street map is added and removed, not hidden: no source, no requests, no attribution.
  function applyGround() {
    if (state.tiles && !map.getSource('osm')) {
      map.addSource('osm', streetSource());
      map.addLayer(streetLayer(dark), 'grid');
    } else if (!state.tiles && map.getSource('osm')) {
      map.removeLayer('osm');
      map.removeSource('osm');
    }
    const visibility = state.tiles ? 'none' : 'visible';
    // Setting it anew would draw a frame.
    if (map.getLayoutProperty('grid', 'visibility') !== visibility) {
      map.setLayoutProperty('grid', 'visibility', visibility);
    }
    updateGrid();
  }

  // Drawing every pixel of a very dense screen only makes the device hot.
  function applyPixelRatio() {
    const wanted = window.devicePixelRatio > 2 ? 2 : null;
    if (wanted === pixelRatio) return;
    pixelRatio = wanted;
    map.setPixelRatio(wanted);
  }

  // Keeps the live camera while past flights are looked at.
  function switchFlight(next) {
    if (next?.id === shownFlight) return;
    if (next && shownFlight === undefined) {
      liveCamera = frameKey || userMoved ? {
        camera: {
          center: map.getCenter(), zoom: map.getZoom(), pitch: map.getPitch(),
          bearing: map.getBearing(), padding: map.getPadding(),
        },
        userMoved,
      } : undefined;
    }
    shownFlight = next?.id;
    unsaved = false;
    setMoved(false);
    frameKey = '';
    if (!next && liveCamera) {
      setMoved(liveCamera.userMoved);
      map.jumpTo(liveCamera.camera);
      liveCamera = undefined;
    }
  }

  function apply() {
    if (!styled || !state) return;
    switchFlight(state.flight);
    updateRings();
    frameView();
    applyGround();
    applyCredit();
    if (!layer) {
      // The local origin waits until there is something nearby to put it at.
      const origin = state.view.receiver || state.view.aircraft.find(hasPosition)
        || state.flight?.points[0];
      if (!origin) return;
      layer = createAircraftLayer({
        frame: makeFrame(origin.lon, origin.lat),
        labels,
        dark,
        sky: SKY[dark ? 'dark' : 'light'],
        reducedMotion: window.matchMedia('(prefers-reduced-motion: reduce)').matches,
      });
      layer.update(state);
      map.addLayer(layer);
      // Only the layer knows where the sky begins; a restored camera may not move again.
      showRingLabels();
    } else {
      layer.update(state);
    }
  }

  map.on('style.load', () => {
    styled = true;
    apply();
  });
  // Only movements that come from the user carry the original event.
  map.on('movestart', (event) => { if (event.originalEvent) userMove(); });
  map.on('moveend', remember);
  const stopLeaving = onLeave(remember);
  // Before the style, so that no other view is shown or loaded first.
  restore();
  map.on('move', showRingLabels);
  map.on('moveend', updateGrid);
  map.on('resize', () => frameView());
  map.on('click', (event) => {
    const hex = layer?.pick(event.point);
    if (hex) onSelect(hex);
  });
  map.on('mousemove', (event) => {
    const hex = layer?.pick(event.point);
    map.getCanvas().style.cursor = hex ? 'pointer' : '';
    layer?.hover(hex);
  });
  map.on('error', (event) => console.warn('3D map:', event.error));
  map.on('webglcontextlost', () => { if (!destroyed) onFail('The 3D view lost its graphics context.'); });
  const visible = () => {
    if (document.hidden) layer?.pause();
    else map.triggerRepaint();
  };
  document.addEventListener('visibilitychange', visible);

  // Shows two aircraft together; counts as the user's move, so Reset view goes back.
  function frameAircraft(hexes) {
    const found = state?.view.aircraft.filter((a) => hexes.includes(a.hex) && hasPosition(a)) ?? [];
    if (!styled || found.length < 2) return;
    userMove();
    const center = { lat: (found[0].lat + found[1].lat) / 2, lon: found[0].lon };
    const points = found.map((a) => worldOffset(center, a.lon, a.lat,
      heightMeters(a.altitude, a.on_ground, state.exaggeration)));
    const { clientWidth: width, clientHeight: height } = container;
    jumpToFit(center, points, {
      left: 70,
      right: width - 100,
      top: 90,
      bottom: Math.max(170, height - state.covered - 130),
    }, MAX_ZOOM);
  }

  return {
    frame: frameAircraft,
    // At the middle of the view; the near ground is drawn larger.
    pixelsPerNm: () => (1.5 * 1852 * 512 * 2 ** map.getZoom())
      / (40075016.7 * Math.cos((map.getCenter().lat * Math.PI) / 180)),
    update(next) {
      const rescaled = state && next.exaggeration !== state.exaggeration;
      state = next;
      applyPixelRatio();
      apply();
      // Automatic framing follows the new height; a camera the user moved stays as it is.
      if (rescaled && styled && !userMoved) frameView(true);
    },
    reset() {
      // On a past flight this is about its framing; the saved live view stays.
      if (!onFlight()) {
        forgetView('3d');
        unsaved = false;
      }
      setMoved(false);
      map.jumpTo({ pitch: PITCH, bearing: 0 });
      frameView(true);
    },
    destroy() {
      destroyed = true;
      remember();
      stopLeaving();
      document.removeEventListener('visibilitychange', visible);
      layer?.dispose();
      map.remove();
    },
  };
}
