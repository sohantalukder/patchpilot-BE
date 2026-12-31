/**
 * @format
 */

import { AppRegistry } from 'react-native';
import { Monitor } from '@sohantalukder/patchpilot-react-native-monitor';
import App from './App';
import { name as appName } from './app.json';

// Before the app registers, so the session covers its whole run. Debug builds send only with sendDebug.
Monitor.start({ sendDebug: true });

AppRegistry.registerComponent(appName, () => App);
