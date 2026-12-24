---
id: maixcam
title: Deploy on MaixCam / MaixCam2
---

import Tabs from '@theme/Tabs';
import TabItem from '@theme/TabItem';

# Deploy on MaixCam / MaixCam2

This document walks you through integrating Sipeed MaixCAM or MaixCAM2 AI cameras with PicoClaw.

MaixCAM and MaixCAM2 are hardware platforms designed for real-world AI vision, audio, and AIoT applications. They provide cost-effective, high-performance processors, along with cameras, displays, Wi-Fi, and an easy-to-use software ecosystem. By deploying PicoClaw on MaixCam or MaixCAM2, you can enable scenarios such as smart monitoring and edge inference.

## Hardware

- MaixCAM
- MaixCAM-Pro
- MaixCAM2

## Prerequisites

- The firmware has been flashed to your MaixCam or MaixCAM2 device, and the device can boot and connect to the network.

- You can access the device through MaixVision or SSH.

## Deployment

### Configure Network

1. Configure networking: if your device is not connected yet, follow MaixPy network setup first.

- [MaixPy Network Settings](https://wiki.sipeed.com/maixpy/doc/en/network/network_settings.html)

2. Get the device IP: go to Settings -> Device Info -> IP Address, or find it from the MaixVision device list on the same LAN.

### Connect via SSH and Deploy PicoClaw

1. Make sure your computer and MaixCam/MaixCam2 are on the same LAN.
2. Use an SSH client to connect to the device IP. The default username/password is `root` / `root`.
3. In the SSH session, run the commands below to download and start PicoClaw:

<Tabs>
	<TabItem value="maixcam" label="MaixCam / MaixCAM-Pro" default>

```bash
curl -L# -o picoclaw_Linux_riscv64.tar.gz \
https://github.com/wenyinos/picoclaw/releases/latest/download/picoclaw_Linux_riscv64.tar.gz

mkdir -p /root/picoclaw
gzip -dc picoclaw_Linux_riscv64.tar.gz | tar -xvf - -C /root/picoclaw
cp /root/picoclaw/picoclaw* /usr/bin
rm -rf /root/picoclaw /root/picoclaw_Linux_riscv64.tar.gz

picoclaw onboard
```

	</TabItem>
	<TabItem value="maixcam2" label="MaixCam2">

```bash
curl -L# -o picoclaw_aarch64.deb \
https://github.com/wenyinos/picoclaw/releases/latest/download/picoclaw_aarch64.deb

dpkg -i picoclaw_aarch64.deb
rm -rf picoclaw_aarch64.deb

picoclaw onboard
```

	</TabItem>
</Tabs>
You can now configure PicoClaw from the terminal.

4. To start PicoClaw Web UI on loopback by default, run:

```bash
picoclaw-launcher -no-browser
```

To open the Web UI from another device on the LAN, explicitly bind a LAN interface
(`picoclaw-launcher -no-browser -public` or `-host <device-ip>`); this exposes the
dashboard to that network, so protect it with TLS/your own access layer. Open
`http://<device-ip>:18800` and enter the one-time setup token from
`/root/.picoclaw/launcher-setup-token` (or `PICOCLAW_LAUNCHER_SETUP_TOKEN`) on first
setup.

### Connect via MaixVision and Deploy PicoClaw

1. Connect to your MaixCam or MaixCam2 device in MaixVision.
2. In MaixVision, create a new Python file and paste the script content below:

	Script: [`install_picoclaw.py`](pathname:///scripts/maixcam/install_picoclaw.py)

3. Click **Run**. PicoClaw will be downloaded and installed on the device, and the PicoClaw Web UI will start.

   Installer behavior:
   - Defaults to release `v1.2.7`; pass `--version vX.Y.Z` to choose another
     release tag, and `--action uninstall` to remove the installation and
     `/root/.picoclaw`.
   - Downloads the release asset and `checksums.txt` from `wenyinos/picoclaw` and
     verifies the asset's SHA-256 before installing; a missing or mismatched
     checksum aborts the install without touching the old installation.
   - On ARM64 it installs the `.deb` with `dpkg`. On RISC-V64 it extracts into a
     staging directory, requires `picoclaw` and `picoclaw-launcher` (the TUI binary
     is optional), then atomically switches `/opt/picoclaw` and `/usr/bin` symlinks.
     Any failure restores the previous installation and cleans the staging files.
   - Starts `picoclaw-launcher -no-browser` on loopback only (no `-public`). The
     script itself starts it on `127.0.0.1`; for LAN access, stop it and run
     `picoclaw-launcher -no-browser -public` or `-host <device-ip>` explicitly, then
     open `http://<device-ip>:18800` and enter the setup token from
     `/root/.picoclaw/launcher-setup-token`.

## Usage example

Below is a simple hands-on example showing how to use PicoClaw with MaixCAM for AI vision development:

1. **Basic setup**: First configure the model and chat channel in the Web UI or TUI. The example below uses `Discord` and the `glm-4.7` model:
   - Channel configuration: see [Discord configuration guide](../channels/discord.md#4-configure).
   - Model configuration: see [Model configuration guide](../configuration/model-list.md).

2. **Generate capture script**: In Discord, talk to PicoClaw and ask it to write and run a MaixPy capture script:

   > Refer to https://wiki.sipeed.com/maixpy/doc/zh/vision/camera.html
   > Please write a MaixPy script that captures an image and saves it to /root/capture.jpg

   ![capture](/img/maixcam/capture.jpeg)

3. **Generate an image-analysis Skill**: Ask PicoClaw to automatically generate a Skill that analyzes the image just captured using a large model:

   > Can you write a skill that uses a large model to analyze the image we just captured?

   ![image_analysis_skill](/img/maixcam/image_analysis_skill.jpeg)

4. **Run image analysis**: Invoke the skill you created to perform an in-depth analysis of the image:

   > Use the skill created earlier to analyze this image. You can use the `glm-4.6v` model; the API_KEY can be found in `.picoclaw/config.json`.

   ![image_analysis_result](/img/maixcam/image_analysis_result.jpeg)

### FAQ

- Large models may not complete complex tasks perfectly in a single turn. If you encounter errors or deviations, guide the model through additional conversational turns to correct them.
- This is a basic image-text workflow example. PicoClaw can do much more—customize models and automated workflows to fit your use case.

## References

For more MaixCam hardware information and usage guides, see:

- [MaixCam Hardware Documentation](https://wiki.sipeed.com/hardware/en/maixcam)
- [MaixPy Documentation](https://wiki.sipeed.com/maixpy/en)
