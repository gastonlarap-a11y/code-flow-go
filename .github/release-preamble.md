> ### Coming from CodeFlow 3.x
>
> 4.0.0 renamed the app, so the updater inside 3.x cannot take this step: it looks for
> `CodeFlow.app` in the disk image and stops. Once, by hand: quit CodeFlow, run the install command
> below, delete `/Applications/CodeFlow.app` and open CoraFlow. On its first start it moves
> `~/CodeFlow` to `~/CoraFlow`, and macOS may ask once for each saved credential whether CoraFlow may
> read it. From then on it updates itself as before.
>
> ### Installing on macOS
>
> One command, and the warning below never appears:
>
> ```sh
> curl -fsSL https://raw.githubusercontent.com/gastonlarap-a11y/coraflow/main/scripts/install-macos.sh | bash
> ```
>
> It downloads this release, checks it against the `.sha256` published beside it, and copies
> `CoraFlow.app` into `/Applications`. Already downloaded the `.dmg` from this page? Point the same
> script at it instead of fetching it again — it is verified the same way:
>
> ```sh
> curl -fsSL https://raw.githubusercontent.com/gastonlarap-a11y/coraflow/main/scripts/install-macos.sh \
>   | CORAFLOW_DMG=~/Downloads/CoraFlow-{{VERSION}}-arm64.dmg bash -s -- v{{VERSION}}
> ```
>
> ### Opening a build downloaded from this page
>
> These artefacts are **not signed with an Apple Developer ID and not notarized**, so a copy
> downloaded through a browser is refused by the operating system. Nothing is wrong with the
> download — the macOS bundle carries an ad-hoc signature that verifies intact, and every artefact
> here has its `.sha256` beside it.
>
> **What decides it is how the file reached the machine, not which version it is.** The refusal
> comes from `com.apple.quarantine`, an attribute browsers write and `curl` does not, and Gatekeeper
> evaluates each bundle it is set on. So: a `.dmg` **downloaded from this page with a browser** is
> refused **every time, on every version** — a new version is a new bundle to evaluate. An update
> the app fetches through its own updater carries no such flag and installs without a word, which is
> why nobody updating in place ever sees this. 2.7.x was exactly the same.
>
> **macOS** — "Apple could not verify that CoraFlow.app is free of malware":
> open **System Settings → Privacy & Security**, scroll to the message naming CoraFlow and click
> **Open Anyway**. The button is offered for about an hour after the attempt, and that copy of the
> app is remembered from then on — the next version you download here is not.
> ([Apple's own instructions](https://support.apple.com/en-us/102445).) The install command above
> avoids the dialog altogether, for this version and every one after it.
>
> **Windows** — "Windows protected your PC": click **More info → Run anyway**. (Windows builds are
> paused: a release without a `.exe` has none to offer, and an install on Windows stays as it is.)
>
> Both warnings say the same thing: the publisher paid no certificate authority. They are not a
> verdict about the file.
