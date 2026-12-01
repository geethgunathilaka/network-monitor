# Network Monitor

A small Windows 10 / 11 tray app that keeps your connection in sight on the
taskbar: live download and upload speed, Wi-Fi signal, ping, router address and
your provider with its public address. It was part of the
[Claude Usage Meter](https://github.com/geethgunathilaka/claude-usage-meter) and
is now its own program.

## What it shows

- **Meter** on the desktop: online or offline, live download and upload, ping,
  Wi-Fi signal, link speed, data used, the route (provider, router, this PC) and
  the latest line checks. Buttons: **Check line**, **Apps**, **Auto**.
- **Taskbar badge**: the live speeds; beside them the Wi-Fi signal in dBm, the
  router address, and the ping with packet loss over the last minute; then the provider's logo and public address. It sits between the
  weather icon and the Start button, and leaves out the provider, then more, when
  there is little room. It can hide while download and upload are both under
  50 kbps, and it stays off full-screen apps. Drag it to move it, click it for
  the apps. Menu: *Speeds on the taskbar* and *Put the speeds back in their
  place*.
- **Tray icons**: the app icon (blue online, red offline) holds the menu; the
  speed icon shows download over upload in Mbps.
- **Apps card**: data each app used in the last 15 minutes and today, from
  Windows' own records, read only when asked. Short downloads can be counted low.
- **Warnings** when the internet goes down or comes back, is slow, or the Wi-Fi
  signal is weak, and a CSV log of them.

## Privacy and data use

There is no account and no telemetry. The app contacts only:

| Address | Why | Switch it off |
|---|---|---|
| `1.1.1.1`, `8.8.8.8` and your router | Ping, to tell whether the line is up | Change `netPingTargets` |
| `ipinfo.io` | Provider name and public IP | Untick the connection path and the provider logo in the menu |
| `speed.cloudflare.com` | Line speed checks, which **use data** (every 15 minutes while on) | **Auto** button |

History and logs stay on your PC in `%APPDATA%\NetworkMonitor`.

## Settings

`%APPDATA%\NetworkMonitor\config.json` (*Settings…* in the menu). The limit for
the badge is `netBadgeMinKbps`. Fatal errors are written to `crash.log` beside it.
On first start the history and settings of the old combined meter are copied from
`%APPDATA%\ClaudeUsageMeter` (not its sign-in key).

Line checks use data. Switch them off with the **Auto** button.

## Build

Requires Go 1.26+ on Windows. The app is not signed, so Windows may warn about
it: choose *More info → Run anyway*.

```sh
go test ./...
go build -trimpath -ldflags "-H windowsgui -s -w -X main.version=v1.3.0" -o network-monitor.exe .
```

Quit the running app before replacing its `.exe`.

## Licence

[MIT](LICENSE) for the code. The Sri Lanka Telecom and Dialog logos in
`internal/ui/logos` are trademarks of their owners, shown only to name your
provider. They are not covered by the licence, and this project is not affiliated
with or endorsed by either company.
