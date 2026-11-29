# Diagnostics

Status: Proposed for v0.1.0

`diagnostics collect --dir DIR` uses `internal/diagnostics/` to select one device and save three files:

| File content | Format |
| --- | --- |
| A limited snapshot of device logs | logcat text |
| The current UI hierarchy | XML |
| A screenshot | PNG |

Send large output directly to disk where possible. Report each path or error in text and JSON. Keep successful files and clearly mark incomplete ones. Define file names and what happens if a file already exists before coding.

Test binary preservation, partial collection, invalid or unwritable destinations, cancellation, and collisions. Device artifacts may contain personal data and should remain in the caller-selected local directory.
