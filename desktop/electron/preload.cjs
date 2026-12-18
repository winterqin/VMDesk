const { contextBridge, ipcRenderer } = require('electron');

contextBridge.exposeInMainWorld('vmdeskDesktop', {
  apiBase: 'http://127.0.0.1:17890',
  wsBase: 'ws://127.0.0.1:17890',
  pickFolder: () => ipcRenderer.invoke('vmdesk:pick-folder'),
  openPath: (p) => ipcRenderer.invoke('vmdesk:open-path', p),
  readClipboard: () => ipcRenderer.invoke('vmdesk:clipboard-read'),
  writeClipboard: (text) => ipcRenderer.invoke('vmdesk:clipboard-write', text),
  captureScreenshot: (savePath) => ipcRenderer.invoke('vmdesk:capture-screenshot', savePath),
});
