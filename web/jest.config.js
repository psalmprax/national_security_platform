const nextJest = require('next/jest');

const createJestConfig = nextJest({ dir: './' });

/** Unit tests cover the pure logic every screen relies on (lib/). */
module.exports = createJestConfig({
    testEnvironment: 'jsdom',
    setupFilesAfterEnv: ['<rootDir>/jest.setup.js'],
    moduleNameMapper: { '^@/(.*)$': '<rootDir>/$1' },
    testPathIgnorePatterns: ['/node_modules/', '/.next/', '/e2e/'],
    collectCoverageFrom: ['lib/format.ts', 'lib/roles.ts', 'lib/stats.ts', 'lib/geo.ts', 'lib/sensors.ts', 'lib/mapStyle.ts', 'lib/warnings.ts'],
    coverageThreshold: { global: { branches: 70, functions: 80, lines: 80, statements: 80 } },
});
