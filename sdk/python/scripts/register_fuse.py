#!/usr/bin/env python3
"""Register the fuse provider (examples/fuse_mode.py) with tb.

Thin wrapper over ``register_modes.py`` with the fuse defaults:

    python sdk/python/scripts/register_fuse.py \
      --tb http://127.0.0.1:12580 --token "$USER_TOKEN"

Routes ``fuse`` and ``fuse-vote`` (add ``fuse-judge`` with ``--models`` when
the plugin has TINGLY_FUSE_JUDGE set). ``--token`` is tb's UserToken.
"""

import sys

from register_modes import main

if __name__ == "__main__":
    sys.exit(main(default_models="fuse,fuse-vote", default_name="tingly-fuse",
                  default_plugin="http://127.0.0.1:8770"))
