<script>
  import { icons } from './icons.js';

  // One icon, in the colour of the text around it. It is decoration: the button
  // or the text beside it carries the name.
  let { name, size = 18 } = $props();
</script>

<svg viewBox="0 -960 960 960" width={size} height={size} aria-hidden="true">
  <path d={icons[name]} fill="currentColor" />
</svg>
