# Embedded PDF typeface

Career Sans SC Regular is a renamed static weight-400 instance of Noto Sans SC,
distributed under SIL OFL 1.1. The complete original notice and license are in
[`licenses/CareerSansSC-OFL.txt`](../../../../licenses/CareerSansSC-OFL.txt).
All source glyphs are retained; each generated PDF embeds its own used subset.
No runtime font downloads or Python dependency are needed by the Go server.

Upstream: [Google Fonts Noto Sans SC](https://github.com/google/fonts/tree/main/ofl/notosanssc).

Verified source `NotoSansSC[wght].ttf` (17,772,300 bytes):

- Git blob: `fb0637bafbcd804fe32152370a1225990745b4bc`
- SHA-256: `a3041811a78c361b1de50f953c805e0244951c21c5bd412f7232ef0d899af0da`
- Original OFL blob: `1c9f43281b8f216c5461fe9ac729afbade7724e4`

Build-time transformation with FontTools 4.68.0:

```sh
uv run --no-project --python 3.12 --with fonttools==4.68.0 python \
  internal/infrastructure/careerpdf/fonts/prepare_font.py '/path/to/NotoSansSC[wght].ttf'
```

The script verifies the source blob, instantiates weight 400, changes family and
PostScript names, and fixes TrueType timestamps to 1980-01-01. The generated
`CareerSansSC-Regular.ttf` SHA-256 is
`0f879910b3e23982487659676566d1afea4cb5b3ff3e28496c34c3c4b5c863a8`.
The source copyright and remaining metadata are retained. The Reserved Font Name
'Source' is not used for the modified family.

The current fpdf cmap writer supports BMP code points only. The renderer checks
both that range and the actual font glyph map, returning a fixed error for
unsupported characters rather than removing or substituting them. DOCX remains
available for valid source Unicode that this PDF format does not support.
