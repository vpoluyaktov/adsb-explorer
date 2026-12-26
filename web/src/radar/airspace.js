// The map data of GET /api/airspace, projected once for drawing. No DOM access.
import { approachLines } from './approach.js';
import { altitudeLabel, labelPoint } from './features.js';

function boundsOf(lines) {
  const box = {
    west: Infinity, east: -Infinity, south: Infinity, north: -Infinity,
  };
  for (const line of lines) {
    for (const [e, n] of line) {
      box.west = Math.min(box.west, e);
      box.east = Math.max(box.east, e);
      box.south = Math.min(box.south, n);
      box.north = Math.max(box.north, n);
    }
  }
  return box;
}

export const emptyMap = () => ({
  areas: [], airports: [], fixes: [], navaids: [], airways: [], approaches: [],
});

// project is (lat, lon) => [e, n]; the data gives [lon, lat].
export function prepareMap(data, project) {
  if (!data?.available) return emptyMap();
  const line = (points) => points.map(([lon, lat]) => project(lat, lon));
  const placed = (item) => ({ ...item, at: project(item.lat, item.lon) });
  const primary = (data.airports || []).find((airport) => airport.primary);
  return {
    approaches: approachLines((primary?.runways || []).map((runway) => line(runway.ends || []))),
    areas: (data.areas || []).map((area) => {
      const rings = area.rings.map(line);
      const text = area.kind === 'B' || area.kind === 'C' ? altitudeLabel(area) : '';
      return {
        kind: area.kind, name: area.name, rings, bounds: boundsOf(rings), text, spot: text ? labelPoint(rings) : undefined,
      };
    }),
    airports: (data.airports || []).map((airport) => ({
      ...placed(airport),
      runways: (airport.runways || []).map((runway) => line(runway.ends)),
    })),
    fixes: (data.fixes || []).map(placed),
    navaids: (data.navaids || []).map(placed),
    airways: (data.airways || []).map((airway) => {
      const points = line(airway.line);
      return {
        id: airway.id, low: airway.low, points, bounds: boundsOf([points]),
      };
    }),
  };
}
