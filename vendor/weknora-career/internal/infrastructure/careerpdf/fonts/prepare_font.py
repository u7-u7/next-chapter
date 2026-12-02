"""Build-time only; run with FontTools 4.68.0 and the verified upstream TTF."""
import hashlib
import sys
from pathlib import Path

from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont

source = Path(sys.argv[1]).read_bytes()
assert hashlib.sha256(source).hexdigest() == "a3041811a78c361b1de50f953c805e0244951c21c5bd412f7232ef0d899af0da"
assert hashlib.sha1(b"blob " + str(len(source)).encode() + b"\0" + source).hexdigest() == "fb0637bafbcd804fe32152370a1225990745b4bc"
font = instantiateVariableFont(TTFont(sys.argv[1], recalcTimestamp=False), {"wght": 400}, inplace=True)
names = {1: "Career Sans SC", 2: "Regular", 3: "CareerSansSC-Regular", 4: "Career Sans SC Regular", 6: "CareerSansSC-Regular", 16: "Career Sans SC", 17: "Regular"}
for record in font["name"].names:
    if record.nameID in names:
        record.string = names[record.nameID].encode(record.getEncoding())
# Fixed TrueType timestamps make regeneration independent of wall-clock time.
font["head"].created = font["head"].modified = 2398377600
font.recalcTimestamp = False
destination = Path(__file__).with_name("CareerSansSC-Regular.ttf")
font.save(destination)
print(hashlib.sha256(destination.read_bytes()).hexdigest())
