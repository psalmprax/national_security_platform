"""Place names and number-plate formats the analyser looks for.

They are the deployment's own: the names of its country's administrative
areas (states and LGAs in Nigeria, regions and districts in Ghana, ...),
read from core-api's public area list (NSP_CORE_API_URL). Without it, a
Nigerian deployment falls back to a short list of Nigerian cities and any
other country to none, so another country's places are never assumed.
"""
import json
import logging
import os
import re
import urllib.request
from typing import Callable, List, Optional

logger = logging.getLogger("locations")

# Used only for a Nigerian deployment that cannot reach core-api.
NIGERIA_FALLBACK = [
    'lagos', 'abuja', 'kano', 'ibadan', 'kaduna', 'port harcourt',
    'benin city', 'maiduguri', 'zaria', 'jos', 'ilorin', 'oyo',
    'enugu', 'abeokuta', 'aba', 'sokoto', 'owerri', 'damaturu'
]

# Number-plate formats known per country; others set NSP_PLATE_PATTERN.
PLATE_PATTERNS = {
    'NG': r'\b([A-Z]{3}-\d{3}[A-Z]{2})\b',
}


def country() -> str:
    """The deployment's country as configured (NSP_COUNTRY, else NSP_TENANT)."""
    code = (os.getenv('NSP_COUNTRY') or os.getenv('NSP_TENANT') or 'NG').strip().upper()
    return 'NG' if code == 'NGA' else code


def _fetch_json(url: str):
    with urllib.request.urlopen(url, timeout=5) as r:
        return json.loads(r.read().decode())


def load_locations(fetch: Callable[[str], dict] = _fetch_json) -> List[str]:
    """Lower-case place names: the country's areas from core-api, or the fallback."""
    base = os.getenv('NSP_CORE_API_URL', '').rstrip('/')
    names = set()
    if base:
        try:
            for level in (1, 2):
                for area in fetch(f"{base}/api/v1/deployment/areas?level={level}").get('areas', []):
                    name = str(area.get('name', '')).strip().lower()
                    if len(name) >= 3:
                        names.add(name)
        except Exception as e:  # unreachable core-api: use the fallback
            logger.warning("could not load area names from core-api: %s", e)
            names = set()
    if not names and country() == 'NG':
        names = set(NIGERIA_FALLBACK)
    return sorted(names, key=lambda n: (-len(n), n))


def plate_pattern() -> Optional[str]:
    """The number-plate regular expression for this deployment, if any."""
    custom = os.getenv('NSP_PLATE_PATTERN')
    if custom:
        re.compile(custom)  # fail early on a bad pattern
        return custom
    return PLATE_PATTERNS.get(country())


def locations_regex(names: List[str]) -> Optional[re.Pattern]:
    """One pattern matching any of the names as whole words."""
    if not names:
        return None
    return re.compile(r'\b(' + '|'.join(re.escape(n) for n in names) + r')\b')
