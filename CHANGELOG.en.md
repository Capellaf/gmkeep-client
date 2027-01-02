# Changelog (English)

The same `## X.Y.Z` sections as `CHANGELOG.md`, in English. New notes go in a `## Unreleased` section at the top, which
the release workflow renames to the version (GMKeep ADR 0225). Versions before 0.12.0 are only in Portuguese.

## 0.19.0

- The reading also keeps the enemy's health when several hits land together, so GMKeep can tell with more certainty why an engage did not kill.

## 0.18.0

- During the reading, the client no longer sends loot, deaths or counts: everything goes together when the reading ends.
- The client tells GMKeep who is in your party during the fight, so GMKeep can analyze each engage of the caller's party.
- Recent ZvZ readings whose capture is still on the PC are sent once more with that information.

## 0.17.1

- Fix: automatic reading opens from a protected Windows folder that other programs on the PC cannot change.
- Fix: the icon next to the clock also shows when automatic reading opens before the Windows taskbar.

## 0.17.0

- The automatic update only installs versions signed by GMKeep: a file swapped on GitHub is refused.
- Fix: the client only connects to GMKeep over a secure connection (https).

## 0.16.0

- The client tells GMKeep which Albion server you are on; a reading from a server other than the guild's is discarded with a notice.
- The guild watch is now called automatic reading, as on the site.

## 0.15.1

- Fix: the guild chest reading now follows what goes in and out of a tab while it is open; before, only what was in
  the tab when it opened counted.

## 0.15.0

- The client sends the abilities (Q, W, E, R, D and F) of whoever dies in the fight, so GMKeep shows them on the
  killboard and regear death and warns when they differ from the build.

## 0.14.0

- The watch no longer reads the guild chests on its own: chests are read only by the button on the site ("Read chests
  now" and "Read the chest now").

## 0.13.3

- Fix: the site's "Download" always gets the client with the same name, `gmkeep-client.exe`, instead of a file with
  the version number.

## 0.13.2

- Fix: the watch creates its start-with-Windows task again, which 0.13.1 could not register.

## 0.13.1

- Fix: the watch creates its start-with-Windows task another way and only when it is missing; the old way made Windows Defender
  block the client.

## 0.13.0

- With the watch on, your Destiny Board and the silver in your banks go to the GMKeep Specs screen on their own.
- With the watch on, guild chest tabs linked to an asset in Finance update on their own when you open them.
- With the watch on, opening the guild season window in the game updates the GMKeep Season screen.
- The meter now goes to GMKeep only at the end of the reading, with everything else.

## 0.12.0

- After an update, the "GMKeep updated" notice shows the first two news of the version. Click the notice to see all of
  them on the site.
