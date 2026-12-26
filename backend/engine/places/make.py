#!/usr/bin/env python3
"""Makes the outlines of this folder again, from meshes that are free to use:

- the microregions and the municipalities of Brazil, by IBGE:
  https://servicodados.ibge.gov.br/api/docs/malhas?versao=3 (quality "minima")
- the countries of the world, by Natural Earth, in the public domain:
  https://www.naturalearthdata.com (admin 0, 1:50m)

The program does not need any of that to run: the files are part of it.

    python3 make.py            the countries and the microregions
    python3 make.py --project  writes in the outlines of the municipalities where they are on Earth
"""

import json
import math
import re
import sys
import urllib.request
from pathlib import Path

HERE = Path(__file__).parent / "outlines"
MESH = "https://servicodados.ibge.gov.br/api/v3/malhas/{}?formato=application/vnd.geo%2Bjson&qualidade=minima&intrarregiao={}"
NAMES = "https://servicodados.ibge.gov.br/api/v1/localidades/microrregioes?view=nivelado"
WORLD = "https://raw.githubusercontent.com/nvkelso/natural-earth-vector/v5.1.2/geojson/ne_50m_admin_0_countries.geojson"
STATES = dict(zip(
    "RO AC AM RR PA AP TO MA PI CE RN PB PE AL SE BA MG ES RJ SP PR SC RS MS MT GO DF".split(),
    "11 12 13 14 15 16 17 21 22 23 24 25 26 27 28 29 31 32 33 35 41 42 43 50 51 52 53".split(),
))


def read(url):
    request = urllib.request.Request(url, headers={"Accept-Encoding": "identity"})
    with urllib.request.urlopen(request, timeout=120) as answer:
        return json.load(answer)


def rings(geometry):
    polygons = geometry["coordinates"] if geometry["type"] == "MultiPolygon" else [geometry["coordinates"]]
    return [ring for polygon in polygons for ring in polygon]


def far(point, start, end):
    """How far a point is from a line."""
    (x, y), (a, b), (c, d) = point, start, end
    length = math.hypot(c - a, d - b)
    if length == 0:
        return math.hypot(x - a, y - b)
    return abs((d - b) * x - (c - a) * y + c * b - d * a) / length


def simple(points, tolerance):
    """The points without the ones that nobody would miss (Douglas-Peucker)."""
    keep, pending = {0, len(points) - 1}, [(0, len(points) - 1)]
    while pending:
        start, end = pending.pop()
        if end - start < 2:
            continue
        at = max(range(start + 1, end), key=lambda i: far(points[i], points[start], points[end]))
        if far(points[at], points[start], points[end]) > tolerance:
            keep.add(at)
            pending += [(start, at), (at, end)]
    return [points[i] for i in sorted(keep)]


def outline(shape, at, tolerance):
    """A path of whole units. A shape that is too small to be seen is a square."""
    kx, x0, ky, y0 = at
    parts, corners = [], []
    for ring in shape:
        placed = [(kx * lng + x0, ky * lat + y0) for lng, lat, *_ in ring]
        corners += placed
        half = len(placed) // 2
        # A ring ends where it begins, and that is no line to be far from.
        placed = simple(placed[: half + 1], tolerance) + simple(placed[half:], tolerance)[1:]
        points = []
        for x, y in placed:
            point = (round(x), round(y))
            if not points or points[-1] != point:
                points.append(point)
        if points and points[0] == points[-1]:
            points.pop()
        if len(points) < 3:
            continue
        path, last = f"M{points[0][0]} {points[0][1]}l", points[0]
        steps = []
        for point in points[1:]:
            steps.append(f"{point[0] - last[0]} {point[1] - last[1]}")
            last = point
        parts.append(re.sub(r" -", "-", path + " ".join(steps)) + "z")
    if not parts:
        x = round(sum(x for x, _ in corners) / len(corners))
        y = round(sum(y for _, y in corners) / len(corners))
        parts.append(f"M{x - 2} {y - 2}h4v4h-4z")
    return "".join(parts)


def frame(shapes, width):
    """The view of some shapes, and what puts a point of the Earth in it."""
    points = [point for shape in shapes for ring in shape for point in ring]
    west, east = min(p[0] for p in points), max(p[0] for p in points)
    south, north = min(p[1] for p in points), max(p[1] for p in points)
    kx = width / (east - west)
    ky = -kx / math.cos(math.radians((south + north) / 2))
    return round(ky * (south - north)), [round(v, 4) for v in (kx, -kx * west, ky, -ky * north)]


def write(name, width, height, at, places):
    rows = ",\n".join(json.dumps(place, ensure_ascii=False, separators=(",", ":")) for place in places)
    (HERE / f"{name}.json").write_text(f'{{"view":"0 0 {width} {height}","at":{json.dumps(at)},"places":[\n{rows}\n]}}\n')


# The names of Natural Earth are the ones of Portugal.
IN_BRAZIL = {
    "AM": "Armênia",
    "BL": "São Bartolomeu",
    "BY": "Belarus",
    "CZ": "Tchéquia",
    "EE": "Estônia",
    "EH": "Saara Ocidental",
    "IE": "Irlanda",
    "IR": "Irã",
    "KE": "Quênia",
    "KY": "Ilhas Cayman",
    "LV": "Letônia",
    "MC": "Mônaco",
    "MF": "São Martinho (França)",
    "MG": "Madagascar",
    "MK": "Macedônia do Norte",
    "MU": "Maurício",
    "MW": "Malaui",
    "NC": "Nova Caledônia",
    "PL": "Polônia",
    "RO": "Romênia",
    "SI": "Eslovênia",
    "SX": "São Martinho (Holanda)",
    "TM": "Turcomenistão",
    "VN": "Vietnã",
    "YE": "Iêmen",
    "SZ": "Essuatíni",
}
IN_FRENCH = {"CN": "Chine", "PN": "Îles Pitcairn", "SX": "Saint-Martin (Pays-Bas)"}


def world():
    features = [f for f in read(WORLD)["features"] if f["properties"]["ADM0_A3"] not in ("ATA", "KAS", "ATC", "IOA")]
    # The names of the whole world, and no country cut by the edge of the drawing.
    at = [2000 / 360, 1000, -2000 / 360 * 1.25, 84 * 2000 / 360 * 1.25]
    places = []
    for feature in features:
        p = feature["properties"]
        code = p["ISO_A2_EH"] if p["ISO_A2_EH"] != "-99" else {"SOL": "XS", "CYN": "XN"}[p["ADM0_A3"]]
        places.append([code, IN_BRAZIL.get(code, p["NAME_PT"]), outline(rings(feature["geometry"]), at, 0.6), p["NAME_EN"], p["NAME_ES"], p["ISO_A3_EH"].replace("-99", ""), p["NAME"], IN_FRENCH.get(code, p["NAME_FR"][0].upper() + p["NAME_FR"][1:])])
    write("world", 2000, round(140 * 2000 / 360 * 1.25), [round(v, 4) for v in at], sorted(places, key=lambda p: (p[0], p[1])))


def microregions():
    names = {str(one["microrregiao-id"]): one["microrregiao-nome"] for one in read(NAMES)}
    shapes = {f["properties"]["codarea"]: rings(f["geometry"]) for f in read(MESH.format("paises/BR", "microrregiao"))["features"]}
    mainland = {code: [ring for ring in shape if max(p[0] for p in ring) < -34.7] or shape for code, shape in shapes.items()}
    # Trindade and Fernando de Noronha would leave no room for the rest.
    for name, code in [*STATES.items(), ("BR", "")]:
        inside = {c: s for c, s in mainland.items() if c.startswith(code) and c != "26019"}
        width = 1000 if code else 1600
        height, at = frame(inside.values(), width)
        places = [[c, names[c], outline(s, at, 0.4)] for c, s in sorted(inside.items())]
        write(f"{name}-micro", width, height, at, places)


def corners(path):
    """The least and the largest x and y of an outline."""
    x = y = 0
    xs, ys = [], []
    for command, body in re.findall(r"([Mlhvz])([^Mlhvz]*)", path):
        numbers = [int(n) for n in re.findall(r"-?\d+", body)]
        if command == "M":
            x, y = numbers
        elif command == "h":
            x += numbers[0]
        elif command == "v":
            y += numbers[0]
        for i in range(0, len(numbers) if command == "l" else 0, 2):
            x, y = x + numbers[i], y + numbers[i + 1]
            xs.append(x), ys.append(y)
        xs.append(x), ys.append(y)
    return min(xs), max(xs), min(ys), max(ys)


def line(pairs):
    """The line that is closest to some points."""
    n = len(pairs)
    mx, my = sum(x for x, _ in pairs) / n, sum(y for _, y in pairs) / n
    k = sum((x - mx) * (y - my) for x, y in pairs) / sum((x - mx) ** 2 for x, _ in pairs)
    return k, my - k * mx, max(abs(k * x + my - k * mx - y) for x, y in pairs)


def project(drawn, mesh):
    across, down = [], []
    for code, path in drawn.items():
        if code not in mesh or not path:
            continue
        points = [p for ring in mesh[code] for p in ring]
        left, right, top, bottom = corners(path)
        across += [(min(p[0] for p in points), left), (max(p[0] for p in points), right)]
        down += [(max(p[1] for p in points), top), (min(p[1] for p in points), bottom)]
    # What was left out of a drawing, as an island, is far from where the line of the others passes.
    for pairs in (across, down):
        while line(pairs)[2] > 0.7:
            k, b, _ = line(pairs)
            pairs.remove(max(pairs, key=lambda p: abs(k * p[0] + b - p[1])))
    (kx, x0, dx), (ky, y0, dy) = line(across), line(down)
    return [round(v, 4) for v in (kx, x0, ky, y0)], round(max(dx, dy), 2), len(across)


def projected():
    for name, code in STATES.items():
        file = HERE / f"{name}.json"
        text = file.read_text()
        mesh = {f["properties"]["codarea"]: rings(f["geometry"]) for f in read(MESH.format(f"estados/{code}", "municipio"))["features"]}
        at, error, count = project({p[0]: p[2] for p in json.loads(text)["places"]}, mesh)
        print(name, at, "at most", error, "units away, by", count, "sides")
        text = re.sub(r'^(\{"view":"[^"]*",)("at":\[[^\]]*\],)?', lambda m: f'{m[1]}"at":{json.dumps(at)},', text)
        file.write_text(text)


if __name__ == "__main__":
    if "--project" in sys.argv:
        projected()
    else:
        world()
        microregions()
