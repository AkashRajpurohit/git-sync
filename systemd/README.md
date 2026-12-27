## Setup GitSync with Systemd

Before you start:

1. In `gitsync.service`, replace `your-user` with the user whose `~/.config/git-sync/config.yaml` should be used.
2. Check that `git-sync` is installed at `/usr/local/bin/git-sync`, or change the path in the `ExecStart` line.
3. Change the schedule after `--cron` if you don't want a backup every day at midnight. Keep the quotes.

```bash
sudo cp gitsync.service /etc/systemd/system/gitsync.service
sudo systemctl daemon-reload
sudo systemctl enable --now gitsync.service
```

See the logs with `journalctl -u gitsync.service -f`.
