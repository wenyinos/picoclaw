import argparse
import hashlib
import os
import platform
import re
import shutil
import signal
import subprocess
import tarfile
import tempfile
import urllib.request
from pathlib import Path


DEFAULT_ACTION = "install"
START_PICOCLAW = True
REPO_SLUG = "wenyinos/picoclaw"
DEFAULT_VERSION = "v1.3.5"
INSTALL_DIR = Path("/opt/picoclaw")
LINK_DIR = Path("/usr/bin")
VERSION_RE = re.compile(r"^v[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.-]+)?$")
MAX_DOWNLOAD_BYTES = 512 * 1024 * 1024


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Install or uninstall picoclaw.")
    parser.add_argument(
        "--action",
        choices=["install", "uninstall"],
        default=DEFAULT_ACTION,
        help=f"Action to perform, defaults to '{DEFAULT_ACTION}'.",
    )
    parser.add_argument(
        "--version",
        default=DEFAULT_VERSION,
        help=f"Release tag to install, defaults to '{DEFAULT_VERSION}'.",
    )
    return parser.parse_args()


def detect_arch() -> str:
    machine = platform.machine().lower()

    if machine in {"aarch64", "arm64"}:
        return "arm64"
    if machine in {"riscv64"}:
        return "riscv64"

    return f"unknown ({machine})"


def ensure_picoclaw_dir() -> Path:
    target_dir = Path("/root/picoclaw")
    target_dir.mkdir(parents=True, exist_ok=True)
    return target_dir


def release_asset_name(arch: str) -> str:
    if arch == "riscv64":
        return "picoclaw_Linux_riscv64.tar.gz"
    if arch == "arm64":
        return "picoclaw_aarch64.deb"
    raise ValueError(f"Unsupported architecture: {arch}")


def get_download_url(arch: str, version: str = DEFAULT_VERSION) -> str:
    if not VERSION_RE.match(version):
        raise ValueError(f"Invalid release version: {version}")
    asset = release_asset_name(arch)
    return f"https://github.com/{REPO_SLUG}/releases/download/{version}/{asset}"


def download_package(url: str, target_dir: Path) -> Path:
    file_name = Path(url).name
    target_path = target_dir / file_name
    tmp_path = target_path.with_suffix(target_path.suffix + ".part")
    try:
        with urllib.request.urlopen(url, timeout=30) as response, open(tmp_path, "wb") as out:
            total = 0
            while True:
                chunk = response.read(1024 * 1024)
                if not chunk:
                    break
                total += len(chunk)
                if total > MAX_DOWNLOAD_BYTES:
                    raise ValueError("Downloaded package exceeds size limit")
                out.write(chunk)
        tmp_path.replace(target_path)
    finally:
        if tmp_path.exists():
            tmp_path.unlink()
    return target_path


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def verify_asset_checksum(asset_path: Path, checksums_path: Path) -> None:
    expected = None
    asset_name = asset_path.name
    for raw_line in checksums_path.read_text(encoding="utf-8").splitlines():
        line = raw_line.strip()
        if not line:
            continue
        parts = line.split()
        if len(parts) < 2:
            continue
        digest, name = parts[0].lower(), parts[-1].lstrip("*")
        if Path(name).name == asset_name:
            expected = digest
            break
    if expected is None:
        raise ValueError(f"Checksum entry not found for {asset_name}")
    actual = sha256_file(asset_path)
    if actual != expected:
        raise ValueError(f"Checksum mismatch for {asset_name}: expected {expected}, got {actual}")


def download_release_artifacts(arch: str, version: str, target_dir: Path) -> tuple[Path, Path]:
    asset_url = get_download_url(arch, version)
    checksums_url = f"https://github.com/{REPO_SLUG}/releases/download/{version}/checksums.txt"
    print(f"Downloading from: {asset_url}")
    asset = download_package(asset_url, target_dir)
    checksums = download_package(checksums_url, target_dir)
    verify_asset_checksum(asset, checksums)
    print("Checksum verified.")
    return asset, checksums


def install_arm64(deb_file: Path) -> None:
    subprocess.run(["dpkg", "-i", str(deb_file)], check=True)


def find_file_recursive(root: Path, file_name: str) -> Path:
    matches = list(root.rglob(file_name))
    if not matches:
        raise FileNotFoundError(f"Required file not found: {file_name}")
    return matches[0]


def safe_extract_tar(tar_file: Path, staging_dir: Path) -> None:
    staging_root = staging_dir.resolve()
    with tarfile.open(tar_file, "r:gz") as tar:
        for member in tar.getmembers():
            if member.issym() or member.islnk() or member.isdev() or member.isfifo():
                raise ValueError(f"Unsupported archive member type: {member.name}")
            target = (staging_root / member.name).resolve()
            if target != staging_root and staging_root not in target.parents:
                raise ValueError(f"Archive member escapes staging directory: {member.name}")
        tar.extractall(path=staging_root)


def atomic_update_symlink(link_path: Path, target: Path) -> None:
    tmp_link = link_path.parent / f".{link_path.name}.picoclaw-new-{os.getpid()}"
    if tmp_link.exists() or tmp_link.is_symlink():
        tmp_link.unlink()
    try:
        tmp_link.symlink_to(target)
        os.replace(tmp_link, link_path)
    finally:
        if tmp_link.exists() or tmp_link.is_symlink():
            tmp_link.unlink()


def install_riscv64(tar_file: Path, work_dir: Path) -> None:
    install_dir = INSTALL_DIR
    install_dir.parent.mkdir(parents=True, exist_ok=True)
    staging_dir = Path(tempfile.mkdtemp(prefix=".picoclaw-staging-", dir=str(install_dir.parent)))
    backup_dir = install_dir.parent / f".picoclaw-backup-{os.getpid()}"
    old_links: dict[Path, str | None] = {}
    try:
        safe_extract_tar(tar_file, staging_dir)
        required_binaries = ["picoclaw", "picoclaw-launcher"]
        optional_binaries = ["picoclaw-launcher-tui"]
        staged_binaries: dict[str, Path] = {}
        for binary_name in required_binaries:
            staged = find_file_recursive(staging_dir, binary_name)
            if not staged.is_file():
                raise FileNotFoundError(f"Required binary is not a regular file: {binary_name}")
            staged.chmod(0o755)
            staged_binaries[binary_name] = staged
        for binary_name in optional_binaries:
            try:
                staged = find_file_recursive(staging_dir, binary_name)
            except FileNotFoundError:
                continue
            if staged.is_file():
                staged.chmod(0o755)
                staged_binaries[binary_name] = staged

        # Move old installation aside, publish the verified staging tree, then
        # update links. Any failure restores the previous installation/links.
        swapped_old = False
        published_new = False
        try:
            if install_dir.exists():
                if backup_dir.exists():
                    shutil.rmtree(backup_dir)
                install_dir.rename(backup_dir)
                swapped_old = True
            staging_dir.rename(install_dir)
            published_new = True
            for binary_name, staged in staged_binaries.items():
                installed_binary = install_dir / staged.relative_to(staging_dir)
                if not installed_binary.exists():
                    installed_binary = find_file_recursive(install_dir, binary_name)
                link_path = LINK_DIR / binary_name
                if link_path.exists() or link_path.is_symlink():
                    old_links[link_path] = os.readlink(link_path) if link_path.is_symlink() else str(link_path)
                else:
                    old_links[link_path] = None
                atomic_update_symlink(link_path, installed_binary)
        except BaseException:
            for link_path, old_target in old_links.items():
                try:
                    if old_target is None:
                        if link_path.exists() or link_path.is_symlink():
                            link_path.unlink()
                    else:
                        atomic_update_symlink(link_path, Path(old_target))
                except OSError:
                    pass
            if published_new and install_dir.exists():
                shutil.rmtree(install_dir, ignore_errors=True)
            if swapped_old and backup_dir.exists():
                backup_dir.rename(install_dir)
            raise
        if swapped_old and backup_dir.exists():
            shutil.rmtree(backup_dir, ignore_errors=True)
    finally:
        if staging_dir.exists():
            shutil.rmtree(staging_dir, ignore_errors=True)


def cleanup_dir(target_dir: Path) -> None:
    if target_dir.exists():
        shutil.rmtree(target_dir)


def stop_picoclaw() -> None:
    process_names = {"picoclaw", "picoclaw-launcher", "picoclaw-launcher-tui"}
    stopped_any = False
    self_pid = os.getpid()

    try:
        ps_result = subprocess.run(["ps", "-eo", "pid=,args="], capture_output=True, text=True, check=False)
    except FileNotFoundError:
        print("ps command not found, skip stopping picoclaw processes.")
        return

    if ps_result.returncode != 0:
        print("Failed to list processes with ps, skip stopping picoclaw processes.")
        return

    for line in ps_result.stdout.splitlines():
        line = line.strip()
        if not line:
            continue

        parts = line.split(maxsplit=1)
        if not parts:
            continue

        try:
            pid = int(parts[0])
        except ValueError:
            continue

        if pid == self_pid:
            continue

        cmdline = parts[1] if len(parts) > 1 else ""
        executable = os.path.basename(cmdline.split(maxsplit=1)[0]) if cmdline else ""
        if executable not in process_names and not any(f"/{name}" in cmdline for name in process_names):
            continue

        try:
            os.kill(pid, signal.SIGTERM)
            stopped_any = True
        except (ProcessLookupError, PermissionError):
            continue

    if stopped_any:
        print("Stopped picoclaw related processes.")
    else:
        print("No running picoclaw related process found.")


def uninstall_arm64() -> None:
    result = subprocess.run(["dpkg", "-l"], capture_output=True, text=True, check=True)
    package_names = []

    for line in result.stdout.splitlines():
        if line.startswith("ii") and "picoclaw" in line:
            package_names.append(line.split()[1])

    if not package_names:
        print("No installed picoclaw package found for arm64.")
        return

    for package_name in package_names:
        print(f"Removing package: {package_name}")
        subprocess.run(["dpkg", "-r", package_name], check=True)


def uninstall_riscv64() -> None:
    for binary_name in ["picoclaw", "picoclaw-launcher", "picoclaw-launcher-tui"]:
        link_path = Path("/usr/bin") / binary_name
        if link_path.exists() or link_path.is_symlink():
            link_path.unlink()
            print(f"Removed link: {link_path}")

    install_dir = Path("/opt/picoclaw")
    if install_dir.exists():
        shutil.rmtree(install_dir)
        print(f"Removed directory: {install_dir}")


def remove_picoclaw_user_dir() -> None:
    user_dir = Path("/root/.picoclaw")
    if user_dir.exists():
        shutil.rmtree(user_dir)
        print(f"Removed directory: {user_dir}")


def start_picoclaw_launcher() -> None:
    launcher_path = shutil.which("picoclaw-launcher")
    if not launcher_path:
        print("picoclaw-launcher not found in PATH, skip start.")
        return

    env = dict(os.environ)
    env["HOME"] = "/root"
    env.setdefault("NO_COLOR", "1")

    subprocess.Popen(
        [launcher_path, "-no-browser"],
        env=env,
        stdin=subprocess.DEVNULL,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
        start_new_session=True,
        close_fds=True,
    )
    print("Started picoclaw-launcher in background.")


if __name__ == "__main__":
    args = parse_args()
    action = args.action

    arch = detect_arch()
    print(f"Arch: {arch}")
    print(f"Action: {action}")

    if action == "install":
        if arch.startswith("unknown"):
            print("Unsupported arch, exiting.")
            raise SystemExit(1)

        picoclaw_dir = ensure_picoclaw_dir()
        print(f"Ensured directory exists: {picoclaw_dir}")

        version = args.version
        if not VERSION_RE.match(version):
            print(f"Invalid version: {version}")
            raise SystemExit(1)

        try:
            downloaded_file, _ = download_release_artifacts(arch, version, picoclaw_dir)
            print(f"Downloaded file: {downloaded_file}")

            if arch == "arm64":
                print("Installing with dpkg...")
                install_arm64(downloaded_file)
            else:
                print("Extracting all files to /opt/picoclaw and creating symlinks...")
                install_riscv64(downloaded_file, picoclaw_dir)
        finally:
            cleanup_dir(picoclaw_dir)
            print(f"Cleaned up directory: {picoclaw_dir}")

        if START_PICOCLAW:
            start_picoclaw_launcher()
    else:
        stop_picoclaw()

        if arch == "arm64":
            uninstall_arm64()
        elif arch == "riscv64":
            uninstall_riscv64()
        else:
            print("Unknown architecture, skipping uninstallation.")

        remove_picoclaw_user_dir()
