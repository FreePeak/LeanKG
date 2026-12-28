import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
// B612 has no Vietnamese: text written by people is set in the system font (class "own").
import '@fontsource/b612/latin-400.css';
import '@fontsource/b612/latin-700.css';
import '@fontsource/b612/extra-400.css';
import '@fontsource/b612/extra-700.css';
import '@fontsource/b612-mono/latin-400.css';
import './styles.css';
import App from './App';

const root = document.getElementById('root');
if (!root) throw new Error('missing #root element');

createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
