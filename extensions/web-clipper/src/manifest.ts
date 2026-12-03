// Chrome Manifest V3 definition with a pinned RSA public key so unpacked
// installs always receive the deterministic extension ID registered by FreeFolio's
// one-click Native Messaging Host installer (`hkkegfenabfhdjlkpfopmhpbbcmnfidj`).

export const PINNED_MANIFEST_KEY =
  'MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAsKwUzomcRpYQaTgqFdbMetD/iNjgLhwkLO2yc373pZkgngicLwwhVyEdMC565j4TF46vZe0ewKapFP8gTRJ0umW3rAlR8UT07FIhqanIGgatqv8YgsPidJB4rfjM4dlD57rA7CXp1mTYN8XYe5Yip8WB5b+GrQ0bbCU/oYTbETh57usTLnxTVa+p781DXbKVHQsAJyFW5/1P6AGhZARjGlxhu73wX0qRXs/ZdNyh2rJF6LY2GorBeNswuq29Bkmz6j/LtfvOVAryFLla1UIj1dRtL7jZn/n8Zgt95rsP0iIh1KNElWA3Ac9Pi86gWOuJhi9Op+SL+Ijs5PpPspzqcwIDAQAB';

export const NATIVE_HOST_NAME = 'com.freefolio.clipper';

export function buildManifest(version: string) {
  return {
    manifest_version: 3,
    name: 'FreeFolio Web Clipper',
    short_name: 'FreeFolio Clipper',
    version,
    description:
      'Clip web pages, highlights, and localized images directly into your local FreeFolio spaces and databases as clean Markdown.',
    key: PINNED_MANIFEST_KEY,
    icons: {
      '16': 'icons/icon-16.png',
      '32': 'icons/icon-32.png',
      '48': 'icons/icon-48.png',
      '128': 'icons/icon-128.png',
    },
    action: {
      default_title: 'FreeFolio Web Clipper',
      default_popup: 'popup/index.html',
      default_icon: {
        '16': 'icons/icon-16.png',
        '32': 'icons/icon-32.png',
      },
    },
    options_ui: {
      page: 'options/index.html',
      open_in_tab: true,
    },
    background: {
      service_worker: 'background.js',
      type: 'module',
    },
    content_scripts: [
      {
        matches: ['http://*/*', 'https://*/*'],
        js: ['content.js'],
        run_at: 'document_idle',
      },
    ],
    permissions: ['activeTab', 'scripting', 'storage', 'contextMenus', 'nativeMessaging'],
    host_permissions: ['http://*/*', 'https://*/*'],
    commands: {
      _execute_action: {
        suggested_key: {
          default: 'Alt+Shift+C',
          mac: 'Alt+Shift+C',
        },
        description: 'Open FreeFolio Web Clipper',
      },
      'toggle-highlighter': {
        suggested_key: {
          default: 'Alt+Shift+H',
          mac: 'Alt+Shift+H',
        },
        description: 'Toggle FreeFolio webpage highlight mode',
      },
    },
  };
}
