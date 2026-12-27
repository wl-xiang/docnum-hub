const tailwindcss = require('tailwindcss');
const autoprefixer = require('autoprefixer');
const chrome82Compat = require('./scripts/postcss-compat82.cjs');

module.exports = {
  plugins: [tailwindcss(), chrome82Compat(), autoprefixer()],
};
