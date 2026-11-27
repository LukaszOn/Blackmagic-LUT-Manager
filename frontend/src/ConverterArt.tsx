import { useId } from 'react';

// Original vector drawing based on the manufacturer's BiDirectional 12G photos.
// No connection or signal state is implied.
export default function ConverterArt() {
  const id = useId();
  return <svg className="converter-art" viewBox="0 0 340 265" aria-hidden="true">
    <defs>
      <linearGradient id={id + '-front'} x1="0" y1="0" x2=".7" y2="1">
        <stop stopColor="#858789"/><stop offset=".45" stopColor="#686b6d"/><stop offset="1" stopColor="#424547"/>
      </linearGradient>
      <linearGradient id={id + '-top'} x2="0" y2="1">
        <stop stopColor="#a2a4a6"/><stop offset="1" stopColor="#7a7d7f"/>
      </linearGradient>
      <linearGradient id={id + '-side'} x2="1" y2=".3">
        <stop stopColor="#5c6063"/><stop offset="1" stopColor="#373b3e"/>
      </linearGradient>
      <linearGradient id={id + '-chrome'} x2="0" y2="1">
        <stop stopColor="#7a8186"/><stop offset=".19" stopColor="#f1f2f2"/>
        <stop offset=".42" stopColor="#b8bdc0"/><stop offset=".7" stopColor="#696f74"/>
        <stop offset=".9" stopColor="#d8dcde"/><stop offset="1" stopColor="#7c8286"/>
      </linearGradient>
    </defs>
    <ellipse cx="173" cy="235" rx="109" ry="11" fill="#000" opacity=".2"/>

    {/* Two BNC barrels opposite the HDMI sockets. */}
    {[91, 154].map(y => <g key={y} transform={`translate(0 ${y})`}>
      <path d="M240-10 254-13 254 14 240 17Z" fill="#282c2f" stroke="#9ba0a4"/>
      <path d="M249-11 283-17 283 7 249 13Z" fill={`url(#${id}-chrome)`} stroke="#9aa1a6"/>
      <path d="m258-12 0 24m5-25v24m4-25v24" stroke="#60676b" opacity=".5"/>
      <ellipse cx="283" cy="-5" rx="6" ry="12" fill={`url(#${id}-chrome)`} stroke="#e3e5e6"/>
      <ellipse cx="285" cy="-5" rx="3" ry="8" fill="#42474a"/>
      <path d="M285-9v8" stroke="#b5a26b" strokeWidth="1.5"/>
    </g>)}

    {/* Thin metal enclosure with a broad printed face and narrow HDMI side. */}
    <path d="M62 51 213 26 248 40 96 66Z" fill={`url(#${id}-top)`} stroke="#a3a6a8"/>
    <path d="M62 51 96 66 96 224 62 208Z" fill={`url(#${id}-side)`} stroke="#73787b"/>
    <path d="M96 66 248 40 248 198 96 224Z" fill={`url(#${id}-front)`} stroke="#878b8e"/>
    <path d="M96 69 248 43M97 221l150-26" stroke="#c1c4c5" opacity=".3"/>
    <path d="m63 205 33 16 151-26v5L96 226l-33-16Z" fill="#2d3235" stroke="#72787c" strokeWidth=".6"/>

    {/* Recessed top USB-C connector and indicator. */}
    <path d="m141 44 17-3 6 2-17 3Z" fill="#272c2f" stroke="#b6b9bb"/>
    <path d="m146 44 12-2" stroke="#92999e" strokeWidth="1.2"/>
    <ellipse cx="189" cy="36" rx="3" ry="1.4" fill="#41474b"/>

    {/* Vertical HDMI sockets in the narrow left face. */}
    {[91, 161].map(y => <g key={y} transform={`translate(76 ${y}) skewY(24)`}>
      <path d="M-7-17H4l4 5v29H-7Z" fill="#15191c" stroke="#a0a5a8" strokeWidth="1.3"/>
      <path d="M-3-12H2l3 4v20H-3Z" fill="#080a0c" stroke="#626a70"/>
      <path d="M0-7v15" stroke="#a6a08b" strokeWidth="1.5"/>
    </g>)}

    {/* Printing follows the actual model's front-face layout. */}
    <g transform="matrix(1 -.17 0 1 105 88)" fontFamily="Arial, sans-serif">
      <text x="61" y="-15" fontSize="7" fill="#e4e5e4">Blackmagicdesign</text>
      <g fill="none" stroke="#f2b52f" strokeWidth="1.2">
        <rect x="128" y="-23" width="5" height="7" rx="1"/>
        <rect x="128" y="-13" width="5" height="7" rx="1"/>
        <rect x="128" y="-3" width="5" height="7" rx="1"/>
      </g>
      <g fill="#f3f3ef" fontSize="5.3">
        <text x="0" y="13">HDMI OUT</text><text x="0" y="91">HDMI IN</text>
        <text x="132" y="31" textAnchor="end">SDI OUT</text><text x="132" y="94" textAnchor="end">SDI IN</text>
      </g>
      <text x="14" y="42" fontSize="10" fontWeight="600" fill="#f2b52f">Micro Converter</text>
      <text x="14" y="58" fontSize="14" fontWeight="700" fill="#f8f8f4">BiDirectional</text>
      <text x="14" y="74" fontSize="13.5" fontWeight="700" fill="#f8f8f4">SDI/HDMI 12G</text>
    </g>
  </svg>;
}
