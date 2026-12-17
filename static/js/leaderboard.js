// Leaderboard: the confetti drifting behind the page
// (<div class="confetti-bg" x-data="confettiBackground()">). The pieces are
// drawn by the template; CSS animates them.
function confettiBackground() {
  var shapes = ['circle', 'square', 'diamond', 'star'];
  var colors = ['#ffd700', '#ff6b6b', '#4ecdc4', '#7c3aed', '#f59e0b', '#10b981', '#f97316', '#ec4899'];

  function pick(list) {
    return list[Math.floor(Math.random() * list.length)];
  }

  function piece() {
    var size = Math.random() * 12 + 8; // 8-20px
    return {
      shape: pick(shapes),
      style: {
        left: Math.random() * 100 + '%',
        top: Math.random() * 100 + '%',
        animationDelay: Math.random() * 6 + 's',
        animationDuration: (Math.random() * 4 + 4) + 's', // 4-8s
        width: size + 'px',
        height: size + 'px',
        backgroundColor: pick(colors),
      },
    };
  }

  return {
    pieces: Array.from({ length: 10 }, piece),
  };
}
