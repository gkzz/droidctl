# Options and profiles

- An option changes how one command runs. Examples include a timeout or output format.
- A profile groups related settings or checks, such as the checks for Appium readiness.

Recovery is explicit in v0.1.0 through `anr dismiss`. A later test runner may support conditions such as `--retry-on anr --max-retries 1` when the caller chooses them. Define the conditions and preserve the original failure and diagnostics before enabling retries.
