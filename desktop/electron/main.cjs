const { app, BrowserWindow, ipcMain, dialog, shell, clipboard } = require('electron');
const path = require('path');
const fs = require('fs');
const http = require('http');
const { spawn } = require('child_process');

const DAEMON_HOST = '127.0.0.1';
const DAEMON_PORT = 17890;
const DAEMON_URL = `http://${DAEMON_HOST}:${DAEMON_PORT}`;

// 兼容打包态 (resources/runtime) 与开发态 (E:\VMDesk)，无需硬编码 E 盘
function resolveRuntimePaths() {
  if (app.isPackaged) {
    const runtimeDir = path.join(process.resourcesPath, 'runtime');
    const vmdeskBin = path.join(runtimeDir, 'bin', 'vmdesk.exe');
    let dataHome = process.env.VMDESK_HOME;
    if (!dataHome) {
      if (process.env.PORTABLE_EXECUTABLE_DIR) {
        dataHome = path.join(process.env.PORTABLE_EXECUTABLE_DIR, 'VMDeskData');
      } else {
        const localApp = process.env.LOCALAPPDATA || app.getPath('userData');
        dataHome = path.join(localApp, 'VMDesk');
      }
    }
    return { vmdeskBin, runtimeDir, dataHome };
  }
  const repoRoot = path.resolve(__dirname, '..', '..');
  return {
    vmdeskBin: path.join(repoRoot, 'bin', 'vmdesk.exe'),
    runtimeDir: path.join(repoRoot, 'runtime'),
    dataHome: process.env.VMDESK_HOME || repoRoot,
  };
}

let mainWindow = null;
let spawnedDaemon = null;

function checkDaemonHealth() {
  return new Promise((resolve) => {
    const req = http.get(`${DAEMON_URL}/api/health`, { timeout: 600 }, (res) => {
      res.resume();
      resolve(res.statusCode === 200);
    });
    req.on('error', () => resolve(false));
    req.on('timeout', () => {
      req.destroy();
      resolve(false);
    });
  });
}

async function ensureDaemonRunning() {
  if (await checkDaemonHealth()) {
    return true;
  }
  const { vmdeskBin, runtimeDir, dataHome } = resolveRuntimePaths();
  if (!fs.existsSync(vmdeskBin)) {
    return false;
  }
  fs.mkdirSync(dataHome, { recursive: true });
  // 让守护进程独立常驻：关闭桌面窗口再重开时，正在运行的 VM 及其虚拟网关/代理/画面不断线
  spawnedDaemon = spawn(vmdeskBin, ['daemon', '--addr', `${DAEMON_HOST}:${DAEMON_PORT}`, '--home', dataHome], {
    windowsHide: true,
    detached: true,
    stdio: 'ignore',
    env: {
      ...process.env,
      VMDESK_HOME: dataHome,
      VMDESK_RUNTIME_DIR: runtimeDir,
    },
  });
  spawnedDaemon.unref();
  for (let i = 0; i < 24; i++) {
    await new Promise((r) => setTimeout(r, 250));
    if (await checkDaemonHealth()) return true;
  }
  return false;
}

function requestJson(method, urlPath, bodyObj) {
  return new Promise((resolve, reject) => {
    const payload = bodyObj ? JSON.stringify(bodyObj) : null;
    const req = http.request(
      {
        hostname: DAEMON_HOST,
        port: DAEMON_PORT,
        path: urlPath,
        method,
        timeout: 8000,
        headers: payload
          ? { 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(payload) }
          : {},
      },
      (res) => {
        let raw = '';
        res.on('data', (c) => (raw += c));
        res.on('end', () => {
          try {
            resolve(JSON.parse(raw));
          } catch {
            resolve({});
          }
        });
      }
    );
    req.on('error', reject);
    req.on('timeout', () => {
      req.destroy();
      reject(new Error('timeout'));
    });
    if (payload) req.write(payload);
    req.end();
  });
}

let allowDirectClose = false;

function createWindow() {
  const iconFile = path.join(__dirname, '..', 'build', 'icon.ico');
  mainWindow = new BrowserWindow({
    width: 1460,
    height: 920,
    minWidth: 1120,
    minHeight: 720,
    title: 'VMDesk — 轻量隔离桌面工作区',
    icon: fs.existsSync(iconFile) ? iconFile : undefined,
    backgroundColor: '#FAF4E1',
    autoHideMenuBar: true,
    webPreferences: {
      preload: path.join(__dirname, 'preload.cjs'),
      contextIsolation: true,
      nodeIntegration: false,
    },
  });

  // 关闭窗口时若仍有虚拟机在运行，像 VMware 一样询问：关机并退出 / 保持后台运行 / 取消
  mainWindow.on('close', async (e) => {
    if (allowDirectClose || process.env.VMDESK_CAPTURE_EXIT === '1') return;
    e.preventDefault();
    try {
      const res = await requestJson('GET', '/api/vms');
      const running = (res.vms || []).filter((v) => v.state === 'running');
      if (running.length === 0) {
        allowDirectClose = true;
        mainWindow.close();
        return;
      }
      const names = running.map((v) => v.name).join('、');
      const choice = await dialog.showMessageBox(mainWindow, {
        type: 'question',
        title: '退出 VMDesk',
        message: `当前有 ${running.length} 台工作区仍在运行（${names}）`,
        detail: '选择「关闭虚拟机并退出」可释放内存，下次打开时全由你手动选择启动；选择「后台继续运行」则下次打开秒连原画面。',
        buttons: ['关闭虚拟机并退出（推荐）', '保持后台运行', '取消'],
        defaultId: 0,
        cancelId: 2,
      });
      if (choice.response === 2) return;
      if (choice.response === 0) {
        await Promise.all(
          running.map((v) =>
            requestJson('POST', `/api/vms/${encodeURIComponent(v.name)}/stop`, { force: false }).catch(() => {})
          )
        );
      }
      allowDirectClose = true;
      mainWindow.close();
    } catch {
      allowDirectClose = true;
      mainWindow.close();
    }
  });

  const devUrl = process.env.VMDESK_DEV_URL;
  if (devUrl) {
    mainWindow.loadURL(devUrl);
  } else {
    mainWindow.loadFile(path.join(__dirname, '..', 'dist', 'index.html'));
  }

  // 支持自动化/AI 验证时启动后自动保存桌面客户端截图
  if (process.env.VMDESK_CAPTURE_PNG) {
    const delayMs = Number(process.env.VMDESK_CAPTURE_DELAY_MS || 5500);
    mainWindow.webContents.on('did-finish-load', () => {
      setTimeout(async () => {
        try {
          if (!mainWindow) return;
          const img = await mainWindow.webContents.capturePage();
          fs.writeFileSync(process.env.VMDESK_CAPTURE_PNG, img.toPNG());
        } catch (_) {}
        if (process.env.VMDESK_CAPTURE_EXIT === '1') {
          app.quit();
        }
      }, delayMs);
    });
  }

  mainWindow.on('closed', () => {
    mainWindow = null;
  });
}

app.whenReady().then(async () => {
  await ensureDaemonRunning();
  createWindow();

  app.on('activate', () => {
    if (BrowserWindow.getAllWindows().length === 0) createWindow();
  });
});

app.on('window-all-closed', () => {
  // 不强杀常驻的 vmdesk daemon，避免正在运行的虚拟机因关闭客户端窗口而丢失虚拟网关连接
  if (process.platform !== 'darwin') app.quit();
});

ipcMain.handle('vmdesk:pick-folder', async () => {
  const res = await dialog.showOpenDialog(mainWindow, {
    title: '选择要挂载到虚拟机的本机目录',
    properties: ['openDirectory', 'createDirectory'],
  });
  if (res.canceled || !res.filePaths.length) return null;
  return res.filePaths[0];
});

ipcMain.handle('vmdesk:open-path', async (_evt, targetPath) => {
  if (!targetPath) return false;
  await shell.openPath(targetPath);
  return true;
});

ipcMain.handle('vmdesk:clipboard-read', async () => {
  return clipboard.readText() || '';
});

ipcMain.handle('vmdesk:clipboard-write', async (_evt, text) => {
  clipboard.writeText(String(text || ''));
  return true;
});

ipcMain.handle('vmdesk:capture-screenshot', async (_evt, savePath) => {
  if (!mainWindow) return { ok: false };
  const image = await mainWindow.webContents.capturePage();
  const out = savePath || path.resolve(__dirname, '..', '..', 'vmdesk-ui-preview.png');
  fs.writeFileSync(out, image.toPNG());
  return { ok: true, path: out };
});
