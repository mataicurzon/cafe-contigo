#!/usr/bin/env bash
set -euo pipefail
bash "$(dirname "$0")/verify-fresh-postgres.sh" milestone_five
bash "$(dirname "$0")/verify-compose-migrations.sh"
