import { connect } from './eventMux';

self.addEventListener('connect', (event) => connect((event as MessageEvent).ports[0]));
