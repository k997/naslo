#!/usr/bin/env bash
# Static regression check: all init templates must invoke the business
# processes' serve subcommand (two-process deployment form, naslo-mht4).
# This test reads source templates only; it does not need libvirt or a running VM.
set -euo pipefail

repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
openrc_conf_content="$repo/scripts/openrc/conf.d/contentd"
openrc_init_content="$repo/scripts/openrc/init.d/contentd"
openrc_conf_manager="$repo/scripts/openrc/conf.d/nas-manager"
openrc_init_manager="$repo/scripts/openrc/init.d/nas-manager"
runit_run_content="$repo/scripts/runit/contentd/run"
runit_run_manager="$repo/scripts/runit/nas-manager/run"
systemd_unit_content="$repo/scripts/systemd/contentd.service"
systemd_unit_manager="$repo/scripts/systemd/nas-manager.service"
installer="$repo/scripts/install.sh"
uninstaller="$repo/scripts/uninstall.sh"

fails=0
pass() { printf '  ✓ %s\n' "$1"; }
fail_() { printf '  ✗ %s\n' "$1"; fails=1; }

if command grep -Eq '^contentd_args="serve([[:space:]]|$)' "$openrc_conf_content"; then
  pass "OpenRC contentd_args starts with serve"
else
  fail_ "OpenRC contentd_args must start with serve"
fi

if command grep -Fq 'command_args_foreground="${contentd_args}"' "$openrc_init_content"; then
  pass "OpenRC init forwards contentd_args to its foreground command"
else
  fail_ "OpenRC init must forward contentd_args"
fi

if command grep -Eq '^nas_manager_args="serve([[:space:]]|$)' "$openrc_conf_manager"; then
  pass "OpenRC nas_manager_args starts with serve"
else
  fail_ "OpenRC nas_manager_args must start with serve"
fi

if command grep -Fq 'command_args_foreground="${nas_manager_args}"' "$openrc_init_manager"; then
  pass "OpenRC init forwards nas_manager_args to its foreground command"
else
  fail_ "OpenRC init must forward nas_manager_args"
fi

if command grep -Eq '^exec chpst -u naslo:naslo @CONTENTD_BIN@ serve([[:space:]]|$)' "$runit_run_content"; then
  pass "runit contentd command invokes serve"
else
  fail_ "runit contentd command must invoke serve"
fi

if command grep -Eq '^exec chpst -u naslo-manager:naslo @NAS_MANAGER_BIN@ serve([[:space:]]|$)' "$runit_run_manager"; then
  pass "runit nas-manager command invokes serve"
else
  fail_ "runit nas-manager command must invoke serve"
fi

if command grep -Fq 'while [ ! -p "$service_link/supervise/control" ]' "$installer" \
    && command grep -Fq 'RUNIT_RESTART_SERVICES+=("$name")' "$installer" \
    && awk '
      /wait_for_runit_supervisor "\$link"/ { wait_line=NR }
      /for u in "\$\{RUNIT_RESTART_SERVICES\[@\]\}"/ { prior_only=NR }
      /sv restart "\$link"/ { restart_line=NR }
      END { exit !(prior_only && wait_line && restart_line && prior_only < wait_line && wait_line < restart_line) }
    ' "$installer" \
    && command grep -Fq 'sv -w 10 shutdown "$service_dir"' "$uninstaller" \
    && awk '
      /shutdown_runit_supervisor "\$service_dir"/ { shutdown_line=NR }
      /rm -rf "\$service_dir\/supervise"/ { remove_line=NR }
      END { exit !(shutdown_line && remove_line && shutdown_line < remove_line) }
    ' "$uninstaller"; then
  pass "runit install preserves fresh DB bootstrap and uninstall waits before cleanup"
else
  fail_ "runit lifecycle must preserve fresh bootstrap and wait before removing supervisor state"
fi

if command grep -Eq '^ExecStart=/usr/local/bin/contentd serve([[:space:]]|$)' "$systemd_unit_content"; then
  pass "systemd ExecStart invokes serve (reference, contentd)"
else
  fail_ "systemd ExecStart reference must invoke serve (contentd)"
fi

if command grep -Eq '^ExecStart=/usr/local/bin/nas-manager serve([[:space:]]|$)' "$systemd_unit_manager"; then
  pass "systemd ExecStart invokes serve (reference, nas-manager)"
else
  fail_ "systemd ExecStart reference must invoke serve (nas-manager)"
fi

printf 'selftest-init-service-commands: %s\n' "$([ "$fails" -eq 0 ] && echo PASS || echo FAIL)"
exit "$fails"
