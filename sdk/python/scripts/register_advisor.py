#!/usr/bin/env python3
"""Register the advisor provider (examples/advisor_mode.py) with tb.

Thin wrapper over ``register_modes.py`` with the advisor defaults:

    python sdk/python/scripts/register_advisor.py \
      --tb http://127.0.0.1:12580 --token "$USER_TOKEN"

Routes ``advisor`` and ``advisor-strict``; pass ``--models`` to route the
other presets (advisor-tools / advisor-always / advisor-direct) too.
``--token`` is tb's UserToken.
"""

import sys

from register_modes import main

if __name__ == "__main__":
    sys.exit(main(default_models="advisor,advisor-strict", default_name="tingly-advisor",
                  default_plugin="http://127.0.0.1:8771"))
