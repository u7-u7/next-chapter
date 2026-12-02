"""Render the bundled Career template without enabling its model workflows.

This module only reads source/config/config.yaml. It does not inspect dotenv,
process credentials, network, databases, or output permissions. Callers own the
destination: a non-secret Compose config may be 0644, private native state 0600.
"""

from __future__ import annotations

from pathlib import Path
import re


AI_SECTIONS = (
    "career_generation",
    "career_rewrite_generation",
    "career_interview_generation",
    "career_roadmap_generation",
    "career_answer",
    "career_agent",
    "career_embedding",
    "career_diagnosis_generation",
)
_TOP_LEVEL_KEY = re.compile(r"(?m)^([A-Za-z_][A-Za-z0-9_]*):")


def _disabled(name: str) -> str:
    return name + ': {"enabled": false, "allowed_model_ids": [], "timeout_seconds": 30}\n'


def _trailing_comments(section: str) -> str:
    lines = section.splitlines(keepends=True)
    start = len(lines)
    while start > 1 and (not lines[start - 1].strip() or lines[start - 1].startswith("#")):
        start -= 1
    return "".join(lines[start:])


def render_config(source: Path) -> str:
    """Return deterministic YAML from a source checkout's public config template.

    Only the named top-level AI namespaces are replaced. Other sections,
    indented prompt literals, and trailing section comments remain intact.
    Duplicate AI namespaces are rejected instead of trusting YAML last-wins.
    """
    text = (source / "config/config.yaml").read_text(encoding="utf-8")
    matches = list(_TOP_LEVEL_KEY.finditer(text))
    result = [text[:matches[0].start()] if matches else text]
    seen = set()
    for index, match in enumerate(matches):
        end = matches[index + 1].start() if index + 1 < len(matches) else len(text)
        section = text[match.start():end]
        name = match.group(1)
        if name not in AI_SECTIONS:
            result.append(section)
            continue
        if name in seen:
            raise ValueError("The source config contains a duplicate Career AI namespace: " + name)
        seen.add(name)
        result.append(_disabled(name) + _trailing_comments(section))
    output = "".join(result).rstrip() + "\n"
    for name in AI_SECTIONS:
        if name not in seen:
            output += "\n" + _disabled(name)
    return output
