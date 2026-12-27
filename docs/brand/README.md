# The logo

These drawings are the source of every logo in the repository. The web UI, the
website and the README use them from here. `cd website && node scripts/brand.ts`
makes the copies and the pictures that have to be elsewhere; run it after a change.

| File | Use |
|---|---|
| `mark.svg` | on light grounds |
| `mark-small.svg` | on light grounds, at 16 px |
| `wordmark.svg` | mark and word, on light grounds |
| `tile.svg` | the mark on a light tile, for dark grounds and as the icon of the app |
| `tile-small.svg` | the same with less margin, up to 32 px |
| `tile-round.svg` | the same as a circle, for profile pictures |
| `favicon.svg` | the small mark on the tile, for any ground, at 16 px |
| `wordmark-on-dark.svg` | tile and word, on dark grounds |

Never put the black mark on a dark ground without its tile. The one exception is
the large mark on the first page of the website, with a weak glow behind the hood
(`website/src/components/Figure.astro`). All else is flat: no gradient, shadow or
outline. The colours are black, white, `#3ecf8e` for the
glasses and `#ededed` for the tile.

The letters are outlines of [Geist](https://github.com/vercel/geist-font) 600, by
Vercel in collaboration with basement.studio, under the SIL Open Font License 1.1.
