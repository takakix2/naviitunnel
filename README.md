<p align="center">
  <img src="assets/naviitunnel-icon.svg" width="128" alt="NaviiTunnel: two links of a chain">
</p>

# NaviiTunnel (beta) — SSH to your machines from anywhere

[日本語](README.ja.md)

**Log in to your Windows PC, Mac or Linux machine at home from any network.**

There is no port to open on the router and no VPN to set up. The command is `nlink`; it runs on Windows, macOS and Linux.

```console
$ nlink home
── home ──
admin@home:~$
```

## Installation

macOS and Linux:

```sh
curl -fsSL https://tunnel.navii.online/install | sh
```

Windows, in PowerShell:

```powershell
iex "& { $(irm https://tunnel.navii.online/install.ps1) }"
```

It is one program in `~/.nlink/bin`. No administrator rights are needed.

## Getting started

```sh
nlink config
```

This opens a page in your browser, where you log in and add your machines.

<p align="center">
  <img src="assets/config-page.png" width="640" alt="The page that nlink config opens: the account, the machines, and a form to add one">
</p>

1. **Log in** with a Google or Apple account.
2. **Add a machine.** "With a code" shows a command. Run it once on the machine: it installs `nlink` there and adds the
   machine.
3. **Connect** from anywhere: `nlink home`

The page is served by `nlink` itself, to your computer only, and ends when you close it.

The same in a terminal:

```sh
nlink login
nlink add --name home      # prints a command to run on the machine
nlink home
```

A Linux machine or Mac that accepts SSH logins can also be added by its address, from the same network ("Over SSH" on
the page). There is nothing to do on the machine then.

```sh
nlink add admin@192.168.1.20 --name home
```

To use another computer too, create a code under "Another computer of yours" on the page, and enter it in `nlink config`
on that computer. It does not have to be on the network of the machines.

## Requirements

| | |
| :--- | :--- |
| Your computer | Windows, macOS or Linux, with an `ssh` client |
| The machine | Windows 11, a Mac, or Linux with systemd and an SSH server (x86_64 or arm64) |

No administrator rights (root) are needed on the machine. If it asks for one `sudo` command to keep running after a reboot, `nlink add` says so.

If the machine has Windows:

- Add it with a code (`nlink add --name NAME`).
- It can be reached while it is awake and you are signed in to Windows.
- There is no SSH server to set up. If it has none, `nlink` downloads OpenSSH from Microsoft for its own use.
- A user name with a space in it does not work.
- `--keep` and `--switch` (see below) are not available.

If the machine is a Mac:

- To add it over SSH, first turn on Remote Login in System Settings > General > Sharing.
- It can be reached while it is awake and you are logged in at its screen.
- `--switch` (see below) is not available.

## Commands

| Command | Description |
| :--- | :--- |
| `nlink config` | Log in, add machines and see them, on a page in your browser |
| `nlink login` / `nlink logout` | Add this computer to your account, or take it out |
| `nlink add --name NAME` | Add a machine. This prints a command to run on it |
| `nlink add USER@ADDRESS --name NAME` | Add a Linux machine or Mac that accepts SSH logins. `USER@ADDRESS` is what you give to `ssh` |
| `nlink NAME` | Log in to a machine |
| `nlink NAME COMMAND` | Run one command there |
| `nlink NAME --keep` | Log in to a shell that goes on when the connection is cut (see below) |
| `nlink list` | List your machines |
| `nlink forget NAME` | Remove a machine, and cut its connections |
| `nlink pcs` | List the computers of your account |
| `nlink update` | Update nlink to the newest version, on this computer and on all machines. This cuts their connections |
| `nlink usage` | Show the data that went through the relay this month, and the limit |
| `nlink help` | Show the most used commands; `nlink help all` shows every one |

On a system set to Japanese, `nlink` speaks Japanese at the terminal; `NLINK_LANG=en` or `NLINK_LANG=ja` picks the language. What goes to a file or a pipe is always English.

### Shells that survive a cut connection

`nlink home --keep` reconnects by itself and shows the same screen again. It needs
[berthd](https://github.com/takakix2/berthd) on the machine. `exit` ends the shell; `berth detach` leaves it running.

### Groups

Make your family or your colleagues members, and they log in to all machines of the group, each with an account of their
own. A group can have up to 6 members.

<p align="center">
  <img src="assets/members.png" width="640" alt="The members on the page: a list of them, and a form to invite one">
</p>

Create an invitation code under "Members" on the page and send it to them. They enter it in `nlink config` on their own
computer. The first invitation starts the group, with you as its administrator. There can be any number of administrators.

A member you remove can no longer log in to any of the machines, and is cut off if connected.

In a terminal, use `nlink members`.

### Inviting someone to one machine

```sh
nlink invite home --name alice --for 7d
```

This prints one line to send to her. She runs it and can log in to `home`, without an account. The line works once, within
an hour, for whoever uses it first.

| Command | Description |
| :--- | :--- |
| `nlink guests home` | List who was invited |
| `nlink guests home forget alice` | Take the invitation back, and cut her connections |
| `nlink invite home --command '/path/x'` | Let the guest run only this command |

### Machines that are closed most of the time

For a Linux machine on someone else's premises, add it with `--switch`. It stays disconnected until someone opens it there:

```sh
nlink open      # for 8 hours; --for 30m changes that
nlink close     # also cuts off whoever is connected
nlink status    # open or closed, and who logged in
```

It closes by itself, and a reboot does not prolong it.

## How it works

```
your computer               relay                     the machine
nlink home
  └ ssh ──────────────────▶  ◀────────────────────── nlink serve
                                                        └▶ SSH server
```

Both sides connect outwards to the relay, so neither needs an open port or a fixed address. SSH runs inside, from end to
end: the relay passes on encrypted data and cannot read it.

When the two sides can reach each other directly, the connection moves off the relay by itself. For this they learn each
other's internet address through the relay and Cloudflare's STUN server. A guest does not learn addresses inside your
network. Setting `NLINK_DIRECT=off` on either side turns this off.

The relay is a service of Navii Labs, and its source is not part of this repository. See the
[Terms of Service](https://tunnel.navii.online/en/terms) and the [Privacy Policy](https://tunnel.navii.online/en/privacy).

## Security

- The machine's host key and your SSH key are exchanged once, when you add the machine, and `nlink` accepts no other host
  key afterwards. This happens inside your own SSH login, or, with a code, through the relay and encrypted with that code.
  The relay never gets the code and cannot read them.
- `nlink` runs its own SSH server on the machine, on 127.0.0.1 only. It takes keys and no passwords.
- Private keys stay on the computer they were made on.
- `nlink add` is refused in a login that came through the relay.
- If a machine or a computer is stolen, `nlink forget` or `nlink pcs forget` shuts it out and cuts its connections. The
  others are not affected.
- A guest can do on the machine what you can, unless you give `--command`.

## Building

With Go 1.26 or later:

```sh
./build.sh      # writes to dist/; keep its files together
go test .
```

## License

[BSD 3-Clause](LICENSE). The components it is built with are listed in
[THIRD-PARTY-NOTICES.txt](THIRD-PARTY-NOTICES.txt); `nlink licenses` prints both.
