# Multi Juicer on iximiuz Labs

iximiuz Labs provides disposable Linux virtual machines (VMs) for hands-on
practice. You can work in the browser's **Terminal** tab or connect to the
same VM over SSH from your local terminal with `labctl`.

The public Multi Juicer playground runs on the iximiuz Labs free tier. Each
session starts its own single-node K3s cluster with 2 vCPUs and 4 GiB of RAM
and installs Multi Juicer automatically.

## Start the public playground

Sign in to iximiuz Labs, open the
[Multi Juicer playground](https://labs.iximiuz.com/playgrounds/multi-juicer-lab-800b1e4a),
and select **Start**. Wait for the startup task to install the Helm release,
then select the **Multi Juicer** tab to open the app over HTTPS.

Install `labctl` to start the same playground from your workstation.
[Install and authenticate `labctl`](https://labs.iximiuz.com/docs/playgrounds/how-to-use-playgrounds)

```bash
labctl auth login
PLAY_ID=$(labctl playground start --quiet multi-juicer-lab-800b1e4a)
labctl playground open "$PLAY_ID"
```

Use the same session ID to open a shell on the VM from your local terminal.

```bash
labctl ssh "$PLAY_ID"
```

## Create your own playground

Download the public manifest to use as the starting point for your own playground.

```bash
labctl playground manifest multi-juicer-lab-800b1e4a > multi-juicer-playground.yaml
```

Set the top-level `name` to `my-multi-juicer` and change `canList`,
`canRead`, and `canStart` under `playground.accessControl` to `[owner]`.
You can adjust the VM resources in `playground.machines` or the chart
version in the `install_multi_juicer` startup task before creating your copy.

```bash
PLAYGROUND=$(labctl playground create my-multi-juicer --base flexbox \
  --file multi-juicer-playground.yaml --quiet)
PLAY_ID=$(labctl playground start --quiet "$PLAYGROUND")
labctl playground open "$PLAY_ID"
```

## Sign in and check the setup

Get the generated admin passcode from the playground's **Terminal** tab or
your SSH session.

```bash
sudo kubectl -n multi-juicer get secret multi-juicer-secret \
  -o 'jsonpath={.data.adminPassword}' | base64 --decode
printf '\n'
```

In the **Multi Juicer** tab, join the `admin` team with that passcode. Then
create a test team and open its Juice Shop instance. If the tab does not
open the login screen, go to `/multi-juicer` on the same HTTPS origin.
The HTTPS endpoint is private to the session owner by default.

If startup fails, inspect the startup task with
`labctl playground tasks "$PLAY_ID"`. When you finish testing, use
`labctl playground destroy "$PLAY_ID"` to delete the session and its data.

For event deployments, see the [production notes](../production-notes/production-notes.md).
