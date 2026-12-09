import { expect, test } from 'bun:test';
import { findSecrets } from './secrets';

test('finds inline, nested-list and list-of-map secrets, and nothing else', () => {
  const lines = [
    'access:', //                                0
    '  api-keys:', //                            1
    '    - "sk-one"', //                         2
    '    - sk-two', //                           3
    '  allow-remote: false', //                  4
    'management:', //                            5
    '  secret-key: "hunter2"', //                6
    '  # token: commented-out values count', //    7
    'codex-api-key:', //                         8
    '  - api-key: "abc"', //                     9
    '    base-url: "https://example.com"', //   10
    'server:', //                               11
    '  github-token: ""', //                    12
    '  port: 8317', //                          13
    '#   api-keys: ["abc"]   # now access.api-keys', // 14
    '# old key sk-ABCDEFGHIJKLMNOPQRSTUV here', //       15
    '#   secret-key: ""', //                          16
    '# allow-remote: false', //                       17
  ];
  const found = findSecrets(lines);
  expect([...found.keys()]).toEqual([2, 3, 6, 7, 9, 12, 14, 15, 16]);
  expect(lines[2].slice(found.get(2))).toBe('"sk-one"');
  expect(lines[6].slice(found.get(6))).toBe('"hunter2"');
  expect(lines[9].slice(found.get(9))).toBe('"abc"');
  expect(lines[14].slice(found.get(14))).toStartWith('["abc"]');
  expect(lines[15].slice(found.get(15))).toStartWith('sk-ABC');
});
