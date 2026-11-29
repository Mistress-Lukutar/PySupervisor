@echo off
rem Test helper: stays alive until killed.
rem Used by internal/core tests and the smoke test config.
:loop
echo healthy: alive
ping -n 6 127.0.0.1 > nul
goto loop
