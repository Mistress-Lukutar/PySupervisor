@echo off
rem Test helper: exits immediately with a failure code.
rem Used by internal/core tests and the smoke test config.
echo crasher: running
exit /b 1
