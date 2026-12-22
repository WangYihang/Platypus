package main

import (
	"archive/zip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
)

// landStep is the grid of the land mask in degrees.
const landStep = 0.25

// writeLand writes which points of a grid are on land, from Natural
// Earth's land polygons (public domain), for the web UI's map to draw as
// dots. It has no borders of countries. The points run from the north
// pole at 180° W eastwards, then row by row; the file has the lengths of
// the alternating runs of sea and land, sea first, in base 36.
func writeLand(zipPath, out string) error {
	rings, err := readLand(zipPath)
	if err != nil {
		return fmt.Errorf("%s: %w", zipPath, err)
	}
	var runs []string
	on, n := false, 0
	for row := range int(180 / landStep) {
		xs := crossings(rings, 90-(float64(row)+0.5)*landStep)
		for col := range int(360 / landStep) {
			lon := -180 + (float64(col)+0.5)*landStep
			after, _ := slices.BinarySearch(xs, lon)
			if land := after%2 == 1; land != on {
				runs = append(runs, strconv.FormatInt(int64(n), 36))
				on, n = land, 0
			}
			n++
		}
	}
	runs = append(runs, strconv.FormatInt(int64(n), 36))
	b, err := json.Marshal(map[string]any{"step": landStep, "runs": strings.Join(runs, " ")})
	if err != nil {
		return err
	}
	fmt.Printf("%s: %d bytes, %d runs\n", out, len(b), len(runs))
	return os.WriteFile(out, append(b, '\n'), 0o644) //nolint:gosec // G306: a source file
}

type point struct{ lon, lat float64 }

// crossings are the longitudes where the outlines cross a latitude, in
// order: a point with an odd number of them to its west is on land.
func crossings(rings [][]point, lat float64) []float64 {
	var xs []float64
	for _, ring := range rings {
		for i := 1; i < len(ring); i++ {
			a, b := ring[i-1], ring[i]
			if (a.lat > lat) != (b.lat > lat) {
				xs = append(xs, a.lon+(lat-a.lat)/(b.lat-a.lat)*(b.lon-a.lon))
			}
		}
	}
	slices.Sort(xs)
	return xs
}

// readLand reads the outlines of a shapefile of polygons.
func readLand(zipPath string) ([][]point, error) {
	z, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = z.Close() }()
	for _, f := range z.File {
		if !strings.HasSuffix(f.Name, ".shp") {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(r)
		if err != nil {
			return nil, err
		}
		return parseShapes(b), r.Close()
	}
	return nil, errors.New("no .shp file")
}

// parseShapes reads the polygon records after the 100-byte header: each
// has a header of 8 bytes, its type (5), its bounds, the number of rings
// and of points, where each ring starts, and the points.
func parseShapes(b []byte) [][]point {
	var rings [][]point
	u32 := func(at int) int { return int(binary.LittleEndian.Uint32(b[at:])) }
	f64 := func(at int) float64 { return math.Float64frombits(binary.LittleEndian.Uint64(b[at:])) }
	for at := 100; at < len(b); at += 8 + 2*int(binary.BigEndian.Uint32(b[at+4:])) {
		rec := at + 8
		if u32(rec) != 5 {
			continue
		}
		parts, points := u32(rec+36), u32(rec+40)
		first := rec + 44 + 4*parts
		for i := range parts {
			end := points
			if i+1 < parts {
				end = u32(rec + 44 + 4*(i+1))
			}
			var ring []point
			for p := u32(rec + 44 + 4*i); p < end; p++ {
				ring = append(ring, point{f64(first + 16*p), f64(first + 16*p + 8)})
			}
			rings = append(rings, ring)
		}
	}
	return rings
}
