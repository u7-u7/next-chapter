"""TEST ONLY: real native parse/service with a controlled partial-flag injection.

The native PDF fixture does not naturally emit Partial; this proves conservative
metadata survives the deployable HTTP service/client, not parser accuracy.
No production environment switch or endpoint enables this injection.
"""
from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[4]
sys.path.insert(0, str(ROOT))
from docreader import private_service as service

# Keep actual State/worker subprocess lifecycle but invoke this test bootstrap in
# each child. Production private_service.py contains no fixture hook.
service.__file__ = __file__
if "--worker" in sys.argv and sys.argv[-1] != "health":
    from docreader.parser import Parser
    original = Parser.parse_file
    def injected(self, *args, **kwargs):
        result = original(self, *args, **kwargs)
        # Native Word text can have no Python blocks (Go reconstructs them).
        # Supply one explicitly synthetic conservative marker for this transport
        # test only; it is not a claim about native Word position accuracy.
        if not result.source_blocks and result.content:
            result.source_blocks = [{"start": 0, "end": len(result.content),
                                     "locator": {"type": sys.argv[-1], "block": 1}}]
        for block in result.source_blocks:
            block["locator"]["partial"] = True
            block["locator"]["mapping"] = "TEST_ONLY_NOT_AUTHORITY"
            block["locator"]["quote"] = "TEST_ONLY_NOT_A_QUOTE"
        return result
    Parser.parse_file = injected
service.main()
