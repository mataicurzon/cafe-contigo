#!/usr/bin/env bash
set -euo pipefail
bash "$(dirname "$0")/verify-fresh-postgres.sh" milestone_three
bash "$(dirname "$0")/verify-compose-migrations.sh"
