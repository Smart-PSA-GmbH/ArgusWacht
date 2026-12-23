// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

// Run from mobile with swift tool/icons.swift. Keep in sync with ic_shield.xml.
import CoreGraphics
import Foundation
import ImageIO

struct Catalog: Decodable {
  struct Entry: Decodable {
    let filename, size, scale: String
  }
  let images: [Entry]
}

let dir = URL(fileURLWithPath: "ios/Runner/Assets.xcassets/AppIcon.appiconset")
let json = try Data(contentsOf: dir.appendingPathComponent("Contents.json"))
let catalog = try JSONDecoder().decode(Catalog.self, from: json)
let space = CGColorSpace(name: CGColorSpace.sRGB)!
for item in catalog.images {
  let n = Int(Double(item.size.split(separator: "x")[0])! * Double(item.scale.dropLast())!)
  let context = CGContext(data: nil, width: n, height: n, bitsPerComponent: 8, bytesPerRow: n * 4,
                          space: space, bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue)!
  context.translateBy(x: 0, y: CGFloat(n))
  context.scaleBy(x: CGFloat(n)/96, y: -CGFloat(n)/96)
  context.setFillColor(red: 16/255, green: 41/255, blue: 67/255, alpha: 1)
  context.fill(CGRect(x: 0, y: 0, width: 96, height: 96))

  func shield(top: CGFloat, side: CGFloat, edge: CGFloat, curve: CGFloat, base: CGFloat) {
    context.move(to: CGPoint(x: 48, y: top))
    context.addLine(to: CGPoint(x: 96-side, y: edge))
    context.addLine(to: CGPoint(x: 96-side, y: 44))
    context.addQuadCurve(to: CGPoint(x: 48, y: base), control: CGPoint(x: 96-side, y: curve))
    context.addQuadCurve(to: CGPoint(x: side, y: 44), control: CGPoint(x: side, y: curve))
    context.addLine(to: CGPoint(x: side, y: edge))
    context.closePath()
    context.fillPath()
  }

  context.setFillColor(gray: 1, alpha: 1)
  shield(top: 13, side: 18, edge: 24, curve: 69, base: 83)
  context.setFillColor(red: 16/255, green: 41/255, blue: 67/255, alpha: 1)
  shield(top: 19, side: 24, edge: 28, curve: 65, base: 76)
  context.setFillColor(gray: 1, alpha: 1)
  context.move(to: CGPoint(x: 27, y: 45))
  context.addQuadCurve(to: CGPoint(x: 69, y: 45), control: CGPoint(x: 48, y: 20))
  context.addQuadCurve(to: CGPoint(x: 27, y: 45), control: CGPoint(x: 48, y: 70))
  context.fillPath()
  context.setFillColor(red: 229/255, green: 69/255, blue: 56/255, alpha: 1)
  context.fillEllipse(in: CGRect(x: 38, y: 35, width: 20, height: 20))
  context.setFillColor(red: 16/255, green: 41/255, blue: 67/255, alpha: 1)
  context.fillEllipse(in: CGRect(x: 43, y: 40, width: 10, height: 10))
  context.setFillColor(gray: 1, alpha: 1)
  context.fillEllipse(in: CGRect(x: 49, y: 40, width: 4, height: 4))
  let path = dir.appendingPathComponent(item.filename)
  let output = CGImageDestinationCreateWithURL(path as CFURL, "public.png" as CFString, 1, nil)!
  CGImageDestinationAddImage(output, context.makeImage()!, nil)
  precondition(CGImageDestinationFinalize(output))
}
